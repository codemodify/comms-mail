package mailui

import (
	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/a11y"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The reading pane's say on a message's security, in two places: a row of
// chips under From — the sender, the signature, the encryption at a
// glance, green, amber or red — and the Security tab, with all there is:
// who checked the sender and what each check found, what the servers that
// forwarded it saw (ARC), the domains that signed it (DKIM), its
// signatures and encryption (security.go). A chip opens the tab at its
// section.

// secTone is what a chip means: nothing either way, good, worth a look,
// worth stopping for.
type secTone int

const (
	secNeutral secTone = iota
	secGood
	secWarn
	secBad
)

// ink is the tone's colour in lk.
func (t secTone) ink(lk style.LookAndFeel) paint2d.Color {
	p := lk.Palette()
	switch t {
	case secGood:
		return p.SuccessInk()
	case secWarn:
		return p.WarningInk()
	case secBad:
		return p.DangerInk()
	}
	return p.TextMuted
}

// The Security tab's sections, which the chips open it at.
const (
	secSectionSender  = "sender"
	secSectionRoute   = "route"
	secSectionForward = "forward"
	secSectionDKIM    = "dkim"
	secSectionCrypto  = "crypto"
)

// secChip is one chip: a mark and a few words in a box of its tone; a
// click, or Return or Space, opens its section.
type secChip struct {
	widget.Base
	Text    string
	Icon    style.ToolIcon
	Tone    secTone
	Section string
	Tip     string
	OnClick func()
	down    bool
}

func newSecChip(tone secTone, icon style.ToolIcon, text, section string) *secChip {
	c := &secChip{Text: text, Icon: icon, Tone: tone, Section: section}
	c.Init(c)
	c.SetWantsFocus(true)
	c.SetFocusVisibleOnly(true)
	return c
}

func (c *secChip) pad() float32 { return style.Dip(c.Look(), 6) }

// chipRadius is the corners of a chip or a tag: square where the look's
// corners are square, else slightly rounded — never a capsule.
func chipRadius(lk style.LookAndFeel) float32 {
	return min(lk.Metrics().RadiusSmall, style.Dip(lk, 3))
}

// iconSize is the mark's side: a little under the text's height.
func (c *secChip) iconSize() float32 { return c.Look().Font().Height() * 0.85 }

func (c *secChip) Measure(k layout.Constraints) paint2d.Point {
	f := c.Look().Font()
	h := f.Height() + style.Dip(c.Look(), 8)
	w := 2*c.pad() + c.iconSize() + style.Dip(c.Look(), 4) + f.Advance(c.Text)
	return k.Constrain(paint2d.Pt(float32(int(w+0.999)), h))
}

func (c *secChip) Arrange(r paint2d.Rect) { c.SetBounds(r) }

func (c *secChip) Paint(ctx *paint2d.Context) {
	lk := c.Look()
	b := c.LocalBounds()
	ink := c.Tone.ink(lk)
	alpha := float32(0.12)
	if c.Hovered() || c.down {
		alpha = 0.22
	}
	rad := chipRadius(lk)
	ctx.DrawRoundRect(b, rad, rad, paint2d.Fill(ink.WithAlpha(alpha)))
	ctx.DrawRoundRect(b.Inset(0.5), rad, rad, paint2d.StrokePaint(ink.WithAlpha(0.7), 1))
	f := lk.Font()
	sz := c.iconSize()
	x := b.Min.X + c.pad()
	style.DrawToolIcon(ctx, paint2d.XYWH(x, b.Min.Y+(b.Dy()-sz)/2, sz, sz), c.Icon, ink, style.IconSetOf(lk))
	x += sz + style.Dip(lk, 4)
	f.Draw(ctx, c.Text, paint2d.Pt(x, b.Min.Y+(b.Dy()-f.Height())/2), lk.Palette().Text)
	if c.State()&style.StateFocused != 0 {
		lk.DrawFocusRing(ctx, b)
	}
}

func (c *secChip) MousePress(e widget.MouseEvent) bool {
	if e.Button == platform.ButtonRight {
		return false
	}
	c.MarkPointerFocus()
	c.down = true
	c.Invalidate()
	return true
}

func (c *secChip) MouseRelease(e widget.MouseEvent) bool {
	was := c.down
	c.down = false
	c.Invalidate()
	if was && c.LocalBounds().Contains(e.Pos) {
		c.fire()
	}
	return true
}

func (c *secChip) KeyPress(e widget.KeyEvent) bool {
	c.MarkKeyboardFocus()
	if e.Key == platform.KeyReturn || e.Key == platform.KeySpace {
		c.fire()
		return true
	}
	return false
}

func (c *secChip) fire() {
	if c.OnClick != nil {
		c.OnClick()
	}
}

func (c *secChip) Describe(n *a11y.Node) {
	n.Role = a11y.RoleButton
	n.Name = c.Text
	n.Description = "Shows the Security tab"
	if c.Tip != "" {
		n.Description = c.Tip
	}
	n.Actions = n.Actions.With(a11y.ActionDefault)
}

func (c *secChip) AccessibleAction(_ int, a a11y.Action) bool {
	if a != a11y.ActionDefault {
		return false
	}
	c.fire()
	return true
}

// securityView is the chips and the tab: rebuilt from the report and what
// the signatures and encryption came to, as each comes in.
type securityView struct {
	chips  *widgets.Wrap
	scroll *widgets.ScrollView
	body   *widgets.FlexBox
	// sections are the tab's, by name; crypto is the lines security.go
	// keeps (securityPart.lines), shown in its section.
	sections map[string]widget.Component
	crypto   widget.Component
	// report and sec are what has come in for the message showing.
	report *mailcore.SecurityReport
	sec    *mailcore.MessageSecurity
	// open selects the tab; jump is the section to show once it is laid
	// out. lookup looks the sender's domain up, looking while it does.
	open    func()
	jump    string
	lookup  func(domain string)
	looking bool
	box     *jumpBox
}

func newSecurityView(crypto widget.Component) *securityView {
	v := &securityView{crypto: crypto, sections: map[string]widget.Component{}}
	v.chips = widgets.NewWrap()
	v.chips.Gap, v.chips.LineGap = 5, 4
	v.chips.SetVisible(false)
	v.body = widgets.NewColumn().WithGap(14)
	v.box = newJumpBox(v)
	v.scroll = widgets.NewScrollView(widgets.NewPad(10, v.box))
	return v
}

// clear is no message.
func (v *securityView) clear() {
	v.report, v.sec, v.jump, v.looking = nil, nil, "", false
	v.chips.ClearChildren()
	v.chips.SetVisible(false)
	v.body.ClearChildren()
	v.box.changed()
	v.scroll.ScrollTo(0)
}

// jumpBox is the tab's sections, and scrolls the tab to the one a chip
// asked for once they are laid out.
//
// It is measured over and over — the reading pane's splitter asks how
// narrow the tab can be on every layout, and the tab view measures it
// besides — and a message with many links has hundreds of lines to wrap
// each time: switching messages crawled while the tab was showing. So it
// answers how narrow it can be itself, keeps what it measured until its
// sections change (or the font does), and lays them out again only when
// its size changes, not when it scrolls.
type jumpBox struct {
	widget.Base
	v        *securityView
	measured map[layout.Constraints]paint2d.Point
	fontH    float32
	laid     paint2d.Point // the size the sections were laid out at
}

// changed is new sections: what was measured and laid out is gone.
func (b *jumpBox) changed() {
	b.measured, b.laid = nil, paint2d.Point{}
}

// MinWidth is as narrow as the tab's lines are let wrap.
func (b *jumpBox) MinWidth() float32 { return style.Dip(b.Look(), 200) }

func newJumpBox(v *securityView) *jumpBox {
	b := &jumpBox{v: v}
	b.Init(b)
	b.Add(v.body)
	return b
}

// Measure, unbounded, is at a narrow width: the lines wrap, and the
// reading pane can be as narrow as its other tabs let it.
func (b *jumpBox) Measure(c layout.Constraints) paint2d.Point {
	if !c.HasMaxW() {
		c.MaxW = style.Dip(b.Look(), 280)
	}
	if fh := b.Look().Font().Height(); fh != b.fontH {
		b.fontH = fh
		b.changed()
	}
	if p, ok := b.measured[c]; ok {
		return p
	}
	p := b.v.body.Measure(c)
	if b.measured == nil {
		b.measured = map[layout.Constraints]paint2d.Point{}
	}
	b.measured[c] = p
	return p
}

func (b *jumpBox) Arrange(r paint2d.Rect) {
	b.SetBounds(r)
	if size := paint2d.Pt(r.Dx(), r.Dy()); size != b.laid {
		b.laid = size
		b.v.body.Arrange(paint2d.Rect{Min: paint2d.Pt(0, 0), Max: size})
	}
	if sec := b.v.sections[b.v.jump]; sec != nil && b.v.jump != "" && r.Dy() > 0 {
		b.v.jump = ""
		top := float32(0)
		for p := widget.Component(sec); p != nil && p != widget.Component(b.v.scroll); p = p.Parent() {
			top += p.Bounds().Min.Y
		}
		b.v.scroll.ScrollTo(b.v.scroll.OffsetY + top - style.Dip(b.Look(), 4))
	}
}

// show rebuilds the chips and the tab for m.
func (v *securityView) show(m mailcore.Message) {
	v.chips.ClearChildren()
	for _, c := range v.chipsFor(m) {
		c.OnClick = func() {
			v.jump = c.Section
			if v.open != nil {
				v.open()
			}
			v.scroll.RequestLayout()
		}
		v.chips.Add(c)
	}
	v.chips.SetVisible(len(v.chips.Children()) > 0)
	v.chips.RequestLayout()

	v.body.ClearChildren()
	v.box.changed()
	v.sections = map[string]widget.Component{}
	section := func(name, title string, rows ...widget.Component) {
		col := widgets.NewColumn(widgets.NewTitle(title)).WithGap(4)
		for _, r := range rows {
			col.Add(r)
		}
		v.sections[name] = col
		v.body.Add(col)
	}
	if v.report != nil {
		section(secSectionSender, "Who sent it", senderRows(m, *v.report)...)
		section(secSectionRoute, "The way it came", routeRows(*v.report)...)
		if rows := forwardRows(*v.report); len(rows) > 0 {
			section(secSectionForward, "Forwarded on the way", rows...)
		}
		section(secSectionDKIM, "Domain signatures (DKIM)", dkimRows(*v.report)...)
		section(secSectionDomain, "The sender's domain", domainRows(fromDomain(m), v.report.Domain, v.looking, v.lookup)...)
	}
	if c, ok := contentOf(m, v.report, v.sec); ok {
		section(secSectionLinks, "Links", linkRows(c)...)
		section(secSectionRemote, "Images and what it would load", remoteRows(c)...)
		if rows := attachRows(m, c); len(rows) > 0 {
			section(secSectionAttach, "Attachments", rows...)
		}
		if rows := headerRows(m, c); len(rows) > 0 {
			section(secSectionHeaders, "Other headers", rows...)
		}
	}
	if v.crypto.Parent() != nil {
		if p, ok := v.crypto.Parent().(*widgets.FlexBox); ok {
			p.Remove(v.crypto)
		}
	}
	section(secSectionCrypto, "Signature and encryption", append([]widget.Component{v.crypto}, cryptoRows(m, v.sec, v.report)...)...)
	v.body.RequestLayout()
}

// fromDomain is the domain of m's From, as a person reads it.
func fromDomain(m mailcore.Message) string { return secwords.FromDomain(m) }

// chipsFor are the chips for m, as few as say it: its sender — the
// warnings about it, when there are any — its signature and encryption,
// risky links, tracking images, a form, risky attachments, the TLS of its
// way here, and a weak signature by From's domain. The rest is the tab's.
func (v *securityView) chipsFor(m mailcore.Message) []*secChip {
	var out []*secChip
	for _, c := range secwords.Chips(m, v.report, v.sec) {
		out = append(out, newSecChip(secTone(c.Tone), markIcon(c.Mark), c.Text, c.Section))
	}
	return out
}

// signatureChip is the signature chip's tone and words, from what the
// signatures came to (nil: not yet).
func signatureChip(sec *mailcore.MessageSecurity) (secTone, string) {
	tone, text := secwords.SignatureChip(sec)
	return secTone(tone), text
}

// resultIcon is the mark for a check's result.
func resultIcon(result string) style.ToolIcon {
	switch result {
	case "pass":
		return style.IconCheck
	case "fail":
		return style.IconError
	case "softfail", "permerror", "temperror", "policy":
		return style.IconWarning
	}
	return style.IconInfo
}

// senderRows are the Who sent it section: who checked the sender, and
// what each check found, then the sender check's warnings and notes.
func senderRows(m mailcore.Message, r mailcore.SecurityReport) []widget.Component {
	return lineRows(secwords.Sender(m, r))
}

// checkWords says one check in a few words: the method, its result, what
// that means, and whether the domain it checked is From's.
func checkWords(c mailcore.AuthCheck) string { return secwords.CheckWords(c) }

// policyWords is what a DMARC policy asks of mail that fails it.
func policyWords(p string) string { return secwords.PolicyWords(p) }

// forwardRows are the Forwarded on the way section: what each server
// that passed the message on saw, as it said (ARC).
func forwardRows(r mailcore.SecurityReport) []widget.Component {
	return lineRows(secwords.Forward(r))
}

// dkimRows are the Domain signatures section: each DKIM-Signature, what
// the server found of it, and what makes one weak.
func dkimRows(r mailcore.SecurityReport) []widget.Component {
	return lineRows(secwords.DKIM(r))
}

// cryptoRows are the Signature and encryption section's lines besides
// security.go's: each signature's key, what checked it, and what is not
// done and what follows.
func cryptoRows(m mailcore.Message, sec *mailcore.MessageSecurity, r *mailcore.SecurityReport) []widget.Component {
	return lineRows(secwords.Crypto(m, sec, r))
}

// signatureDetailRows are what is known of how a signature was made: its
// key, when, with what, and an S/MIME signer's certificate.
func signatureDetailRows(sig mailcore.SignatureCheck) []widget.Component {
	return lineRows(secwords.SignatureDetail(sig))
}

// encryptionRows are whom an encrypted layer is encrypted to — and which
// of them opened it — and with what.
func encryptionRows(enc mailcore.EncryptionCheck) []widget.Component {
	return lineRows(secwords.Encryption(enc))
}

// markIcon is the window's icon for a mark of secwords.
func markIcon(m secwords.Mark) style.ToolIcon {
	switch m {
	case secwords.MarkCheck:
		return style.IconCheck
	case secwords.MarkError:
		return style.IconError
	case secwords.MarkWarning:
		return style.IconWarning
	case secwords.MarkQuestion:
		return style.IconQuestion
	case secwords.MarkMail:
		return style.IconMail
	case secwords.MarkKey:
		return style.IconKey
	case secwords.MarkLock:
		return style.IconLock
	case secwords.MarkForward:
		return style.IconForward
	}
	return style.IconInfo
}

// lineRows are lines of secwords, each a line with its icon.
func lineRows(lines []secwords.Line) []widget.Component {
	var rows []widget.Component
	for _, l := range lines {
		rows = append(rows, iconLine(markIcon(l.Mark), l.Text))
	}
	return rows
}
