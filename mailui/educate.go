package mailui

import (
	"github.com/codemodify/comms-mail/internal/educate"

	"math"
	"strconv"

	widgets "goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// Settings › Security › Educate: email security, step by step, as a
// message goes from YOU to TARGET — the picture of its route
// (educate_route.go), each step numbered and its standards drawn by it as
// tags, and under it each step again: its points, a few words each, of
// what does what. A standard is the same tag everywhere, so the picture
// and the words read together.

// The steps, the problems and the ports are internal/educate's, shared
// with the terminal and the web page; here, as this file draws them.

// step is one of the picture's numbered steps (educate.Step).
type step struct {
	title  string
	points []point
	tags   [][]string
}

// point is one of a step's points and its sub-points (educate.Point).
type point struct {
	text string
	sub  []string
}

// pt is a point, and its sub-points.
func pt(text string, sub ...string) point { return point{text, sub} }

// alt is a group of alternatives; one is a group of one.
func alt(names ...string) []string { return names }

func one(names ...string) [][]string { return educate.One(names...) }

var e2eTags = educate.E2ETags

// lesson is the message and the road Educate explains (educate.Lesson).
type lesson struct {
	signed, encrypted, tls bool
	mx, spf, dkim, dmarc   bool
	mtaSTS, dane           bool
}

func (l lesson) shared() educate.Lesson {
	return educate.Lesson{Signed: l.signed, Encrypted: l.encrypted, TLS: l.tls, MX: l.mx, SPF: l.spf, DKIM: l.dkim, DMARC: l.dmarc, MTASTS: l.mtaSTS, DANE: l.dane}
}

// firstLesson is the one shown first (educate.FirstLesson).
var firstLesson = func() lesson {
	f := educate.FirstLesson
	return lesson{f.Signed, f.Encrypted, f.TLS, f.MX, f.SPF, f.DKIM, f.DMARC, f.MTASTS, f.DANE}
}()

func stepOf(s educate.Step) step {
	out := step{title: s.Title, tags: s.Tags}
	for _, p := range s.Points {
		out.points = append(out.points, point{p.Text, p.Sub})
	}
	return out
}

func scenarioSteps(l lesson) []step {
	var out []step
	for _, s := range educate.Steps(l.shared()) {
		out = append(out, stepOf(s))
	}
	return out
}

func throughStep(l lesson) step { return stepOf(educate.ThroughStep(l.shared())) }
func relayStep(l lesson) step   { return stepOf(educate.RelayStep(l.shared())) }
func submitStep(tls bool) step  { return stepOf(educate.SubmitStep(tls)) }
func fetchStep(tls bool) step   { return stepOf(educate.FetchStep(tls)) }

// problem is what goes wrong on a lesson's road (educate.Problem).
type problem struct {
	text string
	sub  []string
}

func problems(l lesson) []problem {
	var out []problem
	for _, p := range educate.Problems(l.shared()) {
		out = append(out, problem{p.Text, p.Sub})
	}
	return out
}

// problemList is what goes wrong, in red; or, when nothing does, that.
func problemList(ps []problem) widget.Component {
	col := widgets.NewColumn().WithGap(6)
	if len(ps) == 0 {
		ok := widgets.NewIconLabel(style.IconCheck, "")
		ok.Tone = widgets.ToneSuccess
		row := widgets.NewRow(ok).WithGap(6).WithAlign(layout.AlignStart)
		says := widgets.NewColumn(wrapLabel("Nothing on the way reads or changes it"))
		hint := wrapLabel("Look-alikes still get through: step 8 says what catches them")
		hint.Tone = widgets.ToneMuted
		says.Add(hint)
		row.AddFlex(says, 1)
		col.Add(row)
		return col
	}
	for _, p := range ps {
		mark := widgets.NewIconLabel(style.IconWarning, "")
		mark.Tone = widgets.ToneDanger
		row := widgets.NewRow(mark).WithGap(6).WithAlign(layout.AlignStart)
		text := wrapLabel(p.text)
		text.Tone = widgets.ToneDanger
		says := widgets.NewColumn(text).WithGap(2)
		for _, sub := range p.sub {
			l := wrapLabel(sub)
			l.Tone = widgets.ToneMuted
			says.Add(l)
		}
		row.AddFlex(says, 1)
		col.Add(row)
	}
	return col
}

// fakeDomain is the attacker's look-alike domain, as the picture shows it.
const fakeDomain = "acrne.com"

// educateSection is the Educate page: the picture, what its symbols mean,
// which message and road, and each step.
//
// The picture, what its symbols mean — all of them, always — and which
// message and road — what YOU do to it, TLS or not, what the domains
// publish — stay together, in view; under them its steps, the picture
// showing that one, and nothing of what is turned off; and beside the
// steps, email's ports and how they came to be.
func educateSection() widget.Component {
	scene := newRouteScene()
	key := widgets.NewWrap()
	key.Gap, key.LineGap = 16, 6
	for _, sy := range symbols {
		key.Add(newSymbolItem(sy))
	}
	// The steps, a tab each — 1 to 8, as the picture numbers them —
	// rather than one after another.
	pages := make([]*widgets.FlexBox, 8)
	var tabs []widgets.Tab
	for i := range pages {
		pages[i] = widgets.NewColumn()
		tabs = append(tabs, widgets.Tab{Title: strconv.Itoa(i + 1), Content: widgets.NewPad(8, pages[i])})
	}
	stepTabs := widgets.NewTabView(tabs...)
	wrong := widgets.NewColumn()
	l := firstLesson
	var mtaSTS, dane *widgets.Checkbox
	show := func() {
		scene.l = l
		scene.RequestLayout()
		scene.Invalidate()
		// MTA-STS and DANE make TLS between servers a must: without TLS
		// there is nothing for them to do.
		if mtaSTS != nil {
			mtaSTS.SetEnabled(l.tls)
			dane.SetEnabled(l.tls)
		}
		wrong.ClearChildren()
		wrong.Add(problemList(problems(l)))
		wrong.RequestLayout()
		for i, st := range scenarioSteps(l) {
			about := widgets.NewColumn(strong(st.title)).WithGap(6)
			if len(st.tags) > 0 {
				about.Add(altRow(st.tags))
			}
			about.Add(pointList(st.points))
			row := widgets.NewRow(newNumberMark(i + 1)).WithGap(8).WithAlign(layout.AlignStart)
			row.AddFlex(about, 1)
			pages[i].ClearChildren()
			pages[i].Add(row)
			pages[i].RequestLayout()
		}
		stepTabs.RequestLayout()
		stepTabs.Invalidate()
	}
	check := func(text string, on *bool) *widgets.Checkbox {
		c := widgets.NewCheckbox(text, *on, nil)
		c.OnChange = func(v bool) { *on = v; show() }
		return c
	}
	// All the ticks on one line: the message's, the connections', the
	// domains' — a little room between the three.
	mtaSTS, dane = check("MTA-STS", &l.mtaSTS), check("DANE", &l.dane)
	ticks := widgets.NewWrap()
	ticks.Gap, ticks.LineGap = 8, 6
	for i, grp := range [][]*widgets.Checkbox{
		{check("Signed", &l.signed), check("Encrypted", &l.encrypted)},
		{check("TLS", &l.tls), mtaSTS, dane},
		{check("MX", &l.mx), check("SPF", &l.spf), check("DKIM", &l.dkim), check("DMARC", &l.dmarc)},
	} {
		if i > 0 {
			ticks.Add(widgets.NewSpacerSize(6, 0))
		}
		for _, c := range grp {
			ticks.Add(c)
		}
	}
	show()
	side := widgets.NewColumn(widgets.NewTitle("What goes wrong"), wrong).WithGap(10)
	return newEducatePage(widgets.NewColumn(scene, key).WithGap(10), ticks, side, stepTabs, portList(), scene)
}

// port is a port email uses (educate.Port).
type port struct {
	tag  string
	says []string
}

var ports = func() []port {
	var out []port
	for _, p := range educate.Ports {
		out = append(out, port{p.Tag, p.Says})
	}
	return out
}()

// portList is the ports, each its tag and how it came to be.
func portList() widget.Component {
	col := widgets.NewColumn(widgets.NewTitle("Ports, then and now")).WithGap(12)
	for _, pt := range ports {
		says := widgets.NewColumn().WithGap(2)
		for i, line := range pt.says {
			l := wrapLabel(line)
			if i > 0 {
				l.Tone = widgets.ToneMuted
			}
			says.Add(l)
		}
		col.Add(widgets.NewColumn(widgets.NewRow(newProtoChip(pt.tag)), says).WithGap(4))
	}
	return col
}

// educatePage keeps the picture and the ticks under it in view while the
// words under them scroll, so each step can be read with the picture
// beside it — when the page is tall enough to leave the words room
// (pinMin); when not, the picture scrolls with them. What goes wrong
// stands beside the picture, in view with it, and the ports beside the
// steps, where the page is wide enough for both; else each under the
// other.
type educatePage struct {
	widget.Base
	picture widget.Component // the picture, and its key
	ticks   widget.Component // which message and road
	side    widget.Component // what goes wrong
	steps   widget.Component
	ports   widget.Component
	scene   *routeScene
	rule    *widgets.Separator
	words   *pair            // the steps, the ports beside them
	body    *widgets.FlexBox // what scrolls: the words, and the picture when not pinned
	scroll  *widgets.ScrollView
	built   bool // pinned and beside say how it is put together
	pinned  bool
	beside  bool
}

// pinMin is the room the words keep under a pinned picture: some lines
// of them.
const pinMin = 120

// sideMin is the least what goes wrong takes beside the picture; sideGap
// is between them.
const (
	sideMin = 210
	sideGap = 16
)

func newEducatePage(picture, ticks, side, steps, ports widget.Component, scene *routeScene) *educatePage {
	p := &educatePage{picture: picture, ticks: ticks, side: side, steps: steps, ports: ports, scene: scene, rule: widgets.NewSeparator()}
	p.Init(p)
	p.words = newPair(steps, ports)
	p.body = widgets.NewColumn().WithGap(14)
	p.scroll = widgets.NewScrollView(widgets.NewPad(4, p.body))
	p.Add(p.scroll)
	return p
}

func (p *educatePage) MinWidth() float32 { return p.scene.MinWidth() + style.Dip(p.Look(), 8) }

func (p *educatePage) Measure(c layout.Constraints) paint2d.Point {
	w, h := style.Dip(p.Look(), 560), style.Dip(p.Look(), 600)
	if c.HasMaxW() {
		w = c.MaxW
	}
	if c.HasMaxH() {
		h = c.MaxH
	}
	return c.Constrain(paint2d.Pt(w, h))
}

// sideWidth is what goes wrong's width beside a picture in inner.
func (p *educatePage) sideWidth(inner float32) float32 {
	return min(max(inner*0.28, style.Dip(p.Look(), sideMin)), style.Dip(p.Look(), 340))
}

func (p *educatePage) Arrange(r paint2d.Rect) {
	p.SetBounds(r)
	lk := p.Look()
	pad := style.Dip(lk, 4)
	inner := r.Dx() - 2*pad
	ruleH := p.rule.Measure(layout.Constraints{MaxW: r.Dx(), MaxH: -1}).Y
	sw := p.sideWidth(inner)
	pw := inner - sw - style.Dip(lk, sideGap)
	// The ticks under the picture, across the page.
	gap := style.Dip(lk, 10)
	ticksH := p.ticks.Measure(layout.Constraints{MaxW: inner, MaxH: -1}).Y
	pins := func(picH float32) bool { return r.Dy()-(pad+picH+gap+ticksH+pad+ruleH) >= style.Dip(lk, pinMin) }
	// What goes wrong beside the picture, both in view, where they fit;
	// else the picture alone in view; else everything scrolls.
	beside := pw >= p.scene.MinWidth()
	var picH float32
	if beside {
		picH = max(p.picture.Measure(layout.Constraints{MaxW: pw, MaxH: -1}).Y, p.side.Measure(layout.Constraints{MaxW: sw, MaxH: -1}).Y)
		beside = pins(picH)
	}
	if !beside {
		picH = p.picture.Measure(layout.Constraints{MaxW: inner, MaxH: -1}).Y
	}
	pin := pins(picH)
	// The ports beside the steps, under what goes wrong, when it is
	// beside the picture: the steps as wide as the picture.
	p.words.aw, p.words.gap = 0, 0
	if beside {
		p.words.aw, p.words.gap = pw, style.Dip(lk, sideGap)
	}
	if !p.built || pin != p.pinned || beside != p.beside {
		p.built, p.pinned, p.beside = true, pin, beside
		for _, c := range []widget.Component{p.picture, p.ticks, p.side, p.rule, p.scroll} {
			p.Remove(c)
		}
		p.body.ClearChildren()
		if beside {
			p.Add(p.picture)
			p.Add(p.side)
		}
		if pin {
			if !beside {
				p.Add(p.picture)
			}
			p.Add(p.ticks)
			p.Add(p.rule)
		} else {
			p.body.Add(p.picture)
			p.body.Add(p.ticks)
		}
		if !beside {
			p.body.Add(p.side)
		}
		p.body.Add(p.words)
		p.Add(p.scroll)
		p.scroll.ScrollTo(0)
	}
	if !pin {
		p.scroll.Arrange(r)
		return
	}
	if beside {
		p.picture.Arrange(paint2d.XYWH(r.Min.X+pad, r.Min.Y+pad, pw, picH))
		p.side.Arrange(paint2d.XYWH(r.Min.X+pad+pw+style.Dip(lk, sideGap), r.Min.Y+pad, sw, picH))
	} else {
		p.picture.Arrange(paint2d.XYWH(r.Min.X+pad, r.Min.Y+pad, inner, picH))
	}
	p.ticks.Arrange(paint2d.XYWH(r.Min.X+pad, r.Min.Y+pad+picH+gap, inner, ticksH))
	top := r.Min.Y + pad + picH + gap + ticksH + pad
	p.rule.Arrange(paint2d.XYWH(r.Min.X, top, r.Dx(), ruleH))
	p.scroll.Arrange(paint2d.Rect{Min: paint2d.Pt(r.Min.X, top+ruleH), Max: r.Max})
}

// pair is a and b side by side, a aw wide and b gap after it; or, with
// aw 0, b under a.
type pair struct {
	widget.Base
	a, b    widget.Component
	aw, gap float32
}

func newPair(a, b widget.Component) *pair {
	p := &pair{a: a, b: b}
	p.Init(p)
	p.Add(a)
	p.Add(b)
	return p
}

// split is a's width and height, b's, at width w; side by side, or b
// under a.
func (p *pair) split(w float32) (aw, ah, bw, bh float32) {
	aw, bw = w, w
	if p.aw > 0 {
		aw, bw = min(p.aw, w), max(w-p.aw-p.gap, 0)
	}
	return aw, p.a.Measure(layout.Constraints{MaxW: aw, MaxH: -1}).Y, bw, p.b.Measure(layout.Constraints{MaxW: bw, MaxH: -1}).Y
}

func (p *pair) Measure(c layout.Constraints) paint2d.Point {
	w := style.Dip(p.Look(), 560)
	if c.HasMaxW() {
		w = c.MaxW
	}
	_, ah, _, bh := p.split(w)
	if p.aw > 0 {
		return c.Constrain(paint2d.Pt(w, max(ah, bh)))
	}
	return c.Constrain(paint2d.Pt(w, ah+style.Dip(p.Look(), 14)+bh))
}

func (p *pair) Arrange(r paint2d.Rect) {
	p.SetBounds(r)
	aw, ah, bw, bh := p.split(r.Dx())
	p.a.Arrange(paint2d.XYWH(r.Min.X, r.Min.Y, aw, ah))
	if p.aw > 0 {
		p.b.Arrange(paint2d.XYWH(r.Min.X+aw+p.gap, r.Min.Y, bw, bh))
		return
	}
	p.b.Arrange(paint2d.XYWH(r.Min.X, r.Min.Y+ah+style.Dip(p.Look(), 14), bw, bh))
}

// ---- marks ----

// numberMark is a number in a disc of the look's accent: the same in the
// picture and beside its words.
type numberMark struct {
	widget.Base
	n int
}

func newNumberMark(n int) *numberMark {
	m := &numberMark{n: n}
	m.Init(m)
	return m
}

const markSize = 20

func (m *numberMark) Measure(c layout.Constraints) paint2d.Point {
	s := style.Dip(m.Look(), markSize)
	return c.Constrain(paint2d.Pt(s, max(s, m.Look().BoldFont().Height())))
}

func (m *numberMark) Arrange(r paint2d.Rect) { m.SetBounds(r) }

func (m *numberMark) Paint(ctx *paint2d.Context) {
	b := m.LocalBounds()
	s := style.Dip(m.Look(), markSize)
	// Level with the first line of the words beside it.
	drawNumber(ctx, m.Look(), m.n, paint2d.Pt(b.Min.X+s/2, b.Min.Y+max(s, m.Look().BoldFont().Height())/2), s)
}

// drawNumber draws n in a disc of size s centred at c: white on the
// look's blue.
func drawNumber(ctx *paint2d.Context, lk style.LookAndFeel, n int, c paint2d.Point, s float32) {
	disc, ink := numberInks(lk)
	ctx.DrawCircle(c, s/2, paint2d.Fill(disc))
	f := lk.BoldFont()
	t := strconv.Itoa(n)
	f.Draw(ctx, t, paint2d.Pt(c.X-f.Advance(t)/2, c.Y-f.Height()/2), ink)
}

// white is the numbers' and the stop's ink, whatever the look.
var white = paint2d.RGB(1, 1, 1)

// numberInks are a number's disc and figure: the look's accent, darkened
// as far as white on it needs to be read (4.5:1), and white — where a
// look's own text-on-accent can be black, on a light blue.
func numberInks(lk style.LookAndFeel) (disc, ink paint2d.Color) {
	return whiteOn(lk.Palette().Accent), white
}

// whiteOn is c, darkened toward black until white on it reads at 4.5:1.
func whiteOn(c paint2d.Color) paint2d.Color {
	c.A = 1
	for i := 0; i < 20 && contrast(white, c) < 4.5; i++ {
		c = c.Lerp(paint2d.RGB(0, 0, 0), 0.1)
		c.A = 1
	}
	return c
}

// contrast is the WCAG contrast ratio of a and b.
func contrast(a, b paint2d.Color) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// luminance is c's relative luminance (WCAG).
func luminance(c paint2d.Color) float64 {
	lin := func(v float32) float64 {
		x := float64(v)
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// ---- tags ----

const chipGap = 5

// chipSize is the size of name's tag.
func chipSize(lk style.LookAndFeel, name string) (w, h float32) {
	f := lk.Font()
	return f.Advance(name) + style.Dip(lk, 12), f.Height() + style.Dip(lk, 4)
}

// drawChip draws name as a tag in r: an outline and text in the accent.
func drawChip(ctx *paint2d.Context, lk style.LookAndFeel, name string, r paint2d.Rect) {
	p := lk.Palette()
	ink := p.Ink(p.Accent)
	rad := chipRadius(lk)
	ctx.DrawRoundRect(r, rad, rad, paint2d.Fill(p.Field))
	ctx.DrawRoundRect(r, rad, rad, paint2d.StrokePaint(ink, style.Dip(lk, 1.25)))
	f := lk.Font()
	f.Draw(ctx, name, paint2d.Pt(r.Min.X+(r.Dx()-f.Advance(name))/2, r.Min.Y+(r.Dy()-f.Height())/2), ink)
}

// drawMissingChip draws name as a tag that is not there: dashed and in
// red, struck through — where it would be, so its absence shows.
func drawMissingChip(ctx *paint2d.Context, lk style.LookAndFeel, name string, r paint2d.Rect) {
	p := lk.Palette()
	ink := p.Ink(p.Danger)
	rad := chipRadius(lk)
	pen := paint2d.StrokePaint(ink, style.Dip(lk, 1.25))
	pen.Stroke.Dash = []float32{style.Dip(lk, 3), style.Dip(lk, 2)}
	ctx.DrawRoundRect(r, rad, rad, paint2d.Fill(p.Field))
	ctx.DrawRoundRect(r, rad, rad, pen)
	f := lk.Font()
	x := r.Min.X + (r.Dx()-f.Advance(name))/2
	f.Draw(ctx, name, paint2d.Pt(x, r.Min.Y+(r.Dy()-f.Height())/2), ink)
	y := r.Center().Y
	ctx.DrawLine(paint2d.Pt(x-style.Dip(lk, 2), y), paint2d.Pt(x+f.Advance(name)+style.Dip(lk, 2), y), paint2d.StrokePaint(ink, style.Dip(lk, 1.25)))
}

// chipLines breaks names into lines of tags no wider than w, and says how
// wide each line is; a tag wider than w has a line of its own.
func chipLines(lk style.LookAndFeel, names []string, w float32) (lines [][]string, widths []float32) {
	gap := style.Dip(lk, chipGap)
	var cur []string
	var curW float32
	for _, n := range names {
		cw, _ := chipSize(lk, n)
		if len(cur) > 0 && curW+gap+cw > w {
			lines, widths = append(lines, cur), append(widths, curW)
			cur, curW = nil, 0
		}
		if len(cur) > 0 {
			curW += gap
		}
		cur, curW = append(cur, n), curW+cw
	}
	if len(cur) > 0 {
		lines, widths = append(lines, cur), append(widths, curW)
	}
	return lines, widths
}

// placedChip is a tag where it is drawn; group is what it is drawn by in
// the picture, and alt which of that step's groups of alternatives it is
// in. missing is a standard turned off: drawn where it would be, in red,
// struck through.
type placedChip struct {
	name    string
	r       paint2d.Rect
	group   string
	alt     int
	missing bool
}

// placeChips lays names out in lines no wider than w from top, each line
// centred on cx, or from cx when left; and says how tall they are.
func placeChips(lk style.LookAndFeel, names []string, cx, top, w float32, left bool) ([]placedChip, float32) {
	lines, widths := chipLines(lk, names, w)
	gap := style.Dip(lk, chipGap)
	_, ch := chipSize(lk, "X")
	var out []placedChip
	y := top
	for i, line := range lines {
		x := cx
		if !left {
			x -= widths[i] / 2
		}
		for _, n := range line {
			cw, _ := chipSize(lk, n)
			out = append(out, placedChip{name: n, r: paint2d.XYWH(x, y, cw, ch)})
			x += cw + gap
		}
		y += ch + gap
	}
	if len(lines) == 0 {
		return nil, 0
	}
	return out, y - gap - top
}

// protoChip is one standard's tag, as the picture draws it.
type protoChip struct {
	widget.Base
	name string
}

func newProtoChip(name string) *protoChip {
	c := &protoChip{name: name}
	c.Init(c)
	return c
}

func (c *protoChip) Measure(k layout.Constraints) paint2d.Point {
	return k.Constrain(paint2d.Pt(chipSize(c.Look(), c.name)))
}

func (c *protoChip) Arrange(r paint2d.Rect) { c.SetBounds(r) }

func (c *protoChip) Paint(ctx *paint2d.Context) {
	b := c.LocalBounds()
	w, h := chipSize(c.Look(), c.name)
	drawChip(ctx, c.Look(), c.name, paint2d.XYWH(b.Min.X, b.Min.Y, w, h))
}

// pointList is a step's points, lettered a, b, c…, and under each its
// sub-points, numbered i, ii, iii…: a few words each.
func pointList(points []point) *widgets.FlexBox {
	col := widgets.NewColumn().WithGap(2)
	for i, p := range points {
		row := widgets.NewRow(newLetter(string(rune('a'+i)), 14)).WithGap(6).WithAlign(layout.AlignStart)
		row.AddFlex(wrapLabel(p.text), 1)
		col.Add(row)
		for k, sub := range p.sub {
			row := widgets.NewRow(widgets.NewSpacerSize(14, 0), newLetter(roman(k+1), 22)).WithGap(6).WithAlign(layout.AlignStart)
			text := wrapLabel(sub)
			text.Tone = widgets.ToneMuted
			row.AddFlex(text, 1)
			col.Add(row)
		}
	}
	return col
}

// roman is n, 1 to 39, in small roman numerals: a sub-point's number.
func roman(n int) string {
	out := ""
	for _, r := range []struct {
		v int
		s string
	}{{10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
		for n >= r.v {
			out, n = out+r.s, n-r.v
		}
	}
	return out
}

// letter is a point's letter, or a sub-point's numeral, muted, right
// aligned in a column w wide so the points line up.
type letter struct {
	widget.Base
	text string
	w    float32
}

func newLetter(text string, w float32) *letter {
	l := &letter{text: text, w: w}
	l.Init(l)
	return l
}

func (l *letter) Measure(c layout.Constraints) paint2d.Point {
	return c.Constrain(paint2d.Pt(style.Dip(l.Look(), l.w), l.Look().Font().Height()))
}

func (l *letter) Arrange(r paint2d.Rect) { l.SetBounds(r) }

func (l *letter) Paint(ctx *paint2d.Context) {
	b := l.LocalBounds()
	f := l.Look().Font()
	f.Draw(ctx, l.text, paint2d.Pt(b.Max.X-f.Advance(l.text), b.Min.Y), l.Look().Palette().TextMuted)
}

// altRow is groups' tags in a row that wraps, a group of alternatives
// kept together and joined by "or".
func altRow(groups [][]string) *widgets.Wrap {
	w := widgets.NewWrap()
	w.Gap = chipGap + 3
	for _, grp := range groups {
		if len(grp) == 1 {
			w.Add(newProtoChip(grp[0]))
			continue
		}
		row := widgets.NewRow().WithGap(chipGap).WithAlign(layout.AlignCenter)
		for i, n := range grp {
			if i > 0 {
				or := widgets.NewLabel("or")
				or.Tone = widgets.ToneMuted
				row.Add(or)
			}
			row.Add(newProtoChip(n))
		}
		w.Add(row)
	}
	return w
}

// ---- what the symbols mean ----

// symbol is one of the picture's symbols, and what it means.
type symbol struct {
	draw func(ctx *paint2d.Context, lk style.LookAndFeel, box paint2d.Rect)
	says string
}

var symbols = []symbol{
	{envelopeSymbol(envelope{}), "A message"},
	{envelopeSymbol(envelope{seal: true}), "Signed by you"},
	{envelopeSymbol(envelope{lock: true}), "Encrypted to TARGET"},
	{envelopeSymbol(envelope{stamp: true}), "Signed by its domain"},
	{func(ctx *paint2d.Context, lk style.LookAndFeel, box paint2d.Rect) {
		y := box.Center().Y
		drawArrow(ctx, lk, paint2d.Pt(box.Min.X+style.Dip(lk, 1), y), paint2d.Pt(box.Max.X-style.Dip(lk, 1), y), inksOf(lk).good)
	}, "TLS"},
}

// envelopeSymbol draws e in the middle of a symbol's box.
func envelopeSymbol(e envelope) func(*paint2d.Context, style.LookAndFeel, paint2d.Rect) {
	return func(ctx *paint2d.Context, lk style.LookAndFeel, box paint2d.Rect) {
		w, _ := envSize(lk)
		drawEnvelope(ctx, lk, paint2d.Pt(box.Min.X+w/2+style.Dip(lk, 2), box.Center().Y), e)
	}
}

// symbolItem is a symbol and what it means, in a line.
type symbolItem struct {
	widget.Base
	sy symbol
}

func newSymbolItem(sy symbol) *symbolItem {
	it := &symbolItem{sy: sy}
	it.Init(it)
	return it
}

// iconBox is the room a symbol is drawn in.
func (it *symbolItem) iconBox() (w, h float32) {
	ew, eh := envSize(it.Look())
	return ew + style.Dip(it.Look(), 10), eh * 1.5
}

func (it *symbolItem) Measure(c layout.Constraints) paint2d.Point {
	iw, ih := it.iconBox()
	f := it.Look().Font()
	return c.Constrain(paint2d.Pt(iw+style.Dip(it.Look(), 6)+f.Advance(it.sy.says), max(ih, f.Height())))
}

func (it *symbolItem) Arrange(r paint2d.Rect) { it.SetBounds(r) }

func (it *symbolItem) Paint(ctx *paint2d.Context) {
	b := it.LocalBounds()
	iw, ih := it.iconBox()
	f := it.Look().Font()
	it.sy.draw(ctx, it.Look(), paint2d.XYWH(b.Min.X, b.Min.Y+(b.Dy()-ih)/2, iw, ih))
	f.Draw(ctx, it.sy.says, paint2d.Pt(b.Min.X+iw+style.Dip(it.Look(), 6), b.Min.Y+(b.Dy()-f.Height())/2), it.Look().Palette().Text)
}

// strong is a line of bold text, at the body's size, that wraps: a step's
// name over its words.
func strong(text string) *widgets.Label {
	l := widgets.NewLabel(text)
	l.Bold, l.Wrap = true, true
	return l
}
