package mailcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"goframework.io/codecs-text-unicode/idna"
	smtp "goframework.io/networking-smtp"
)

// smtpDialTimeout bounds the TCP connect; each wait for the server after
// it is bounded as RFC 5321 4.5.3.2 says (networking-smtp's defaults).
var smtpDialTimeout = 20 * time.Second

// SendSMTP submits RFC822 on the account's SMTP server, through
// goframework's networking-smtp: TLS by the account's mode (implicit TLS,
// or STARTTLS required: a stripped offer is refused, never sent in the
// clear), credentials never in cleartext but to this machine, PLAIN else
// LOGIN, XOAUTH2 with a token got at sign-in, every line sent with CRLF.
//
// A server may take the message for some recipients and refuse others:
// then it went to those, and the error is a *PartlySentError naming the
// refused, which is never retried (that would send it twice).
func SendSMTP(cfg ServerConfig, from string, to []string, raw []byte) error {
	if strings.TrimSpace(cfg.Host) == "" {
		return fmt.Errorf("smtp: empty host")
	}
	host := cfg.HostPort(smtpPorts)
	user := cfg.Username(from)
	pass := cfg.Password()

	settings := smtp.Settings{
		TLS: tlsClientConfig(host),
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: smtpDialTimeout}
			return d.DialContext(ctx, network, address)
		},
	}
	switch cfg.Mode(smtpPorts) {
	case TLSImplicit:
		settings.Security = smtp.ImplicitTLS
	case TLSStartTLS:
		settings.Security = smtp.StartTLS
	default:
		settings.Security = smtp.NoTLS
	}
	if strings.EqualFold(strings.TrimSpace(cfg.Auth), "xoauth2") {
		settings.Auth = smtp.XOAuth2(user, func(context.Context) (string, error) {
			return resolveAccessToken(cfg, user)
		})
	} else if user != "" && pass != "" {
		settings.Auth = smtp.Password(user, pass) // PLAIN, else LOGIN
	}

	envelope := smtp.Envelope{From: ExtractAddr(from), Size: int64(len(raw))}
	for _, rcpt := range to {
		if rcpt = ExtractAddr(rcpt); rcpt != "" {
			envelope.To = append(envelope.To, rcpt)
		}
	}
	if len(envelope.To) == 0 {
		return fmt.Errorf("smtp: no usable recipient in To/Cc/Bcc")
	}
	// A domain not in ASCII goes in the envelope as IDNA's A-labels
	// (networking-smtp's ToASCII), so it needs no SMTPUTF8 there; a local
	// part not in ASCII does, and so does a header holding UTF-8 (an
	// address written in it as typed): the message is then UTF-8 mail.
	settings.ToASCII = idna.ToASCII
	envelope.UTF8 = !isASCII(localPart(envelope.From)) || !headerIsASCII(raw)
	for _, rcpt := range envelope.To {
		envelope.UTF8 = envelope.UTF8 || !isASCII(localPart(rcpt))
	}

	ctx := context.Background()
	client, err := smtp.Dial(ctx, host, settings)
	if err != nil {
		return smtpError(host, err)
	}
	defer client.Close()
	delivery, err := client.SendRaw(ctx, envelope, bytes.NewReader(raw))
	var refused *smtp.RecipientsError
	if errors.As(err, &refused) && len(delivery.Accepted) > 0 {
		return &PartlySentError{Accepted: delivery.Accepted, Err: refused}
	}
	if err != nil {
		return smtpError(host, err)
	}
	return nil
}

// localPart is an address's part before its last "@" (the whole of one
// without).
func localPart(address string) string {
	if at := strings.LastIndexByte(address, '@'); at >= 0 {
		return address[:at]
	}
	return address
}

// headerIsASCII says whether raw's header (up to the first empty line)
// is 7-bit.
func headerIsASCII(raw []byte) bool {
	header := raw
	if end := bytes.Index(raw, []byte("\r\n\r\n")); end >= 0 {
		header = raw[:end]
	} else if end := bytes.Index(raw, []byte("\n\n")); end >= 0 {
		header = raw[:end]
	}
	for _, c := range header {
		if c >= 0x80 {
			return false
		}
	}
	return true
}

// smtpError keeps comms-mail's own words for the refusals that need the
// account changed, so the user knows what to change.
func smtpError(host string, err error) error {
	switch {
	case errors.Is(err, smtp.ErrNoStartTLS):
		return fmt.Errorf("%w (%w)", errNoSTARTTLS("smtp", host), err)
	case errors.Is(err, smtp.ErrCleartext):
		return fmt.Errorf("smtp: refusing to send credentials to %s over an unencrypted connection "+
			`(use "tlsMode":"ssl" or "starttls"): %w`, host, err)
	}
	return err
}

// PartlySentError is a message the server took for some recipients and
// refused for others: it went to Accepted. It is not retried.
type PartlySentError struct {
	Accepted []string
	Err      *smtp.RecipientsError
}

func (e *PartlySentError) Error() string {
	return "sent to " + strings.Join(e.Accepted, ", ") + ", but not to every recipient: " + e.Err.Error()
}

func (e *PartlySentError) Unwrap() error { return e.Err }

// ExtractAddr is the bare address inside a header value, so
// "Ada <ada@example.com>" gives "ada@example.com".
func ExtractAddr(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '<'); i >= 0 {
		if j := strings.IndexByte(s[i:], '>'); j > 0 {
			return strings.TrimSpace(s[i+1 : i+j])
		}
	}
	if i := strings.IndexByte(s, ','); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func splitAddrs(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if a := ExtractAddr(p); a != "" {
			out = append(out, a)
		}
	}
	return out
}

// QueuedError says a message could not be sent just now, for a reason that
// may pass — the network, a server answering "try later" — and waits in the
// Outbox to be sent again. It is not lost, and must not be sent again by
// hand: that would send it twice.
type QueuedError struct{ Reason string }

func (e *QueuedError) Error() string {
	return "not sent yet — it is in the Outbox and will be sent when the server answers (" + e.Reason + ")"
}

// transientSendError reports whether an SMTP failure may pass by itself:
// the network, or a 4xx reply (networking-smtp's Temporary). A 5xx (a
// rejected address, a refused login), a message partly sent, or a
// configuration problem will not, and retrying it only repeats it.
func transientSendError(err error) bool {
	if errors.Is(err, ErrLocked) {
		return true // it goes once comms-mail is unlocked
	}
	var partly *PartlySentError
	if errors.As(err, &partly) {
		return false
	}
	return smtp.Temporary(err)
}
