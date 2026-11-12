package mailcore

import (
	"testing"
)

// FuzzSecurityReport reads a message's header as the security report and
// the sender check do: Authentication-Results and ARC's (RFC 8601 and
// Microsoft 365's form), DKIM-Signature tags, Received lines (the route),
// and the look-alike test of the sender's domain against known ones.
func FuzzSecurityReport(f *testing.F) {
	for _, s := range []string{
		"Authentication-Results: mx.google.com;\r\n       dkim=pass header.i=@example.com header.s=s1 header.b=abc;\r\n       spf=pass (google.com: domain of a@example.com designates 1.2.3.4 as permitted sender) smtp.mailfrom=a@example.com;\r\n       dmarc=pass (p=REJECT sp=REJECT dis=NONE) header.from=example.com\r\n" +
			"ARC-Authentication-Results: i=1; mx.microsoft.com 1; spf=pass smtp.mailfrom=example.com; dkim=pass header.d=example.com; arc=none\r\n" +
			"ARC-Seal: i=1; a=rsa-sha256; d=microsoft.com; s=arcselector; cv=none; b=x\r\n" +
			"DKIM-Signature: v=1; a=rsa-sha1; c=relaxed/relaxed; d=example.com; s=s1; t=1700000000; x=1700086400; l=100; h=from:to; bh=x; b=y\r\n" +
			"Received: from mail.example.com (mail.example.com [192.0.2.1]) by mx.google.com with ESMTPS id x (version=TLS1_3 cipher=TLS_AES_256_GCM_SHA384 bits=256/256); Mon, 1 Jan 2024 00:00:00 -0800 (PST)\r\n" +
			"Received: from [127.0.0.1] (localhost [IPv6:::1]) by mail.example.com (Postfix) with LMTP;\r\n\tMon, 1 Jan 2024 00:00:00 +0000\r\n" +
			"From: \"Ada\" <ada@examp1e.com>\r\nAutocrypt: addr=ada@example.com; keydata=x\r\n\r\nbody\r\n",
		"Authentication-Results: spf=fail (sender IP is 1.2.3.4) smtp.mailfrom=x.example; dkim=none (message not signed) header.d=none;dmarc=fail action=quarantine header.from=x.example;compauth=fail reason=000\r\nFrom: a@x.example\r\n\r\n",
		"Authentication-Results: i=2; \"quoted;id\" (comment (nested; still) here); dkim=pass\r\nFrom: =?utf-8?q?B=C3=A9?= <b@xn--bcher-kva.example>\r\n\r\n",
	} {
		f.Add([]byte(s))
	}
	known := knownPeople{
		addrs:   map[string]bool{"ada@example.com": true},
		names:   map[string][]string{"ada": {"ada@example.com"}},
		domains: map[string]bool{"example.com": true, "paypal.com": true},
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		r := securityReportFor(raw, map[string]bool{"google.com": true}, map[string]bool{"example.com": true})
		_ = r
		var m Message
		if msg, err := ParseRFC822(raw, "", ""); err == nil {
			m.From = msg.From
		}
		a, ok := authFromRaw(raw, m.From)
		if !ok {
			return
		}
		a.apply(&m)
		_ = checkSender(m, known)
	})
}

// FuzzAuthResults reads one Authentication-Results value, and a
// Received line, by themselves.
func FuzzAuthResults(f *testing.F) {
	for _, s := range []string{
		"mx.example.org; dkim=pass header.d=example.com; spf=softfail smtp.mailfrom=b@c",
		"i=3; a.example; arc=pass (\"oldest-pass\"=0)",
		"from x (y [1.2.3.4]) by z with ESMTPSA (TLS1.2) id 1; Mon, 1 Jan 2024 00:00:00 +0000",
		"((((;\"\"\";)))",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		for _, r := range readAuthHeader(v).results {
			_ = authCheck(r, "example.com")
		}
		_ = dkimSignature(v, "example.com", nil)
		_ = readReceived(v)
		_ = registrableDomain(domainOf(v))
		_ = skeleton(v)
		_ = editDistanceOne(v, "example.com")
	})
}
