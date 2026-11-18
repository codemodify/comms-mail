package mailui

import (
	"strings"
	"time"

	"github.com/codemodify/comms-mail/internal/secwords"
	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui/a11y"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	paint2d "goframework.io/graphics-paint2d"
)

// The way a message came, drawn as Settings › Security › Educate draws
// it: each server a disc, each hop an arrow down to the next — green with
// TLS, red in the clear, grey inside one organisation or where the server
// did not say — and by it the protocol, the TLS and cipher, and when, how
// long after the hop before (mailcore.RouteHop).

// routeView is the drawing: the hops the headers say, and the last, from
// your mailbox to you, as comms-mail fetches it (fetch, nil for none).
type routeView struct {
	widget.Base
	hops  []mailcore.RouteHop
	fetch *mailcore.ConnectionInfo
}

func newRouteView(hops []mailcore.RouteHop, fetch *mailcore.ConnectionInfo) *routeView {
	v := &routeView{hops: hops, fetch: fetch}
	v.Init(v)
	return v
}

// edges are the arrows: the hops, then the fetch as one more.
func (v *routeView) edges() []mailcore.RouteHop { return secwords.Edges(v.hops, v.fetch) }

// fetchWhen is the line under the fetch's arrow: the server, and the
// certificate it showed.
func (v *routeView) fetchWhen() string { return secwords.FetchWhen(v.fetch) }

// The drawing's measures, 1x: a disc's side, the room beside it, and an
// arrow's length — two lines of words beside it.
const (
	hopDisc = 24
	hopGap  = 10
)

func (v *routeView) rowH() float32 {
	return max(style.Dip(v.Look(), hopDisc), v.Look().Font().Height())
}

func (v *routeView) edgeH() float32 { return 2*v.Look().Font().Height() + style.Dip(v.Look(), 10) }

// nodes are the discs: where it started, then each server that took it.
func (v *routeView) nodes() []routeNode { return secwords.Nodes(v.hops, v.fetch) }

type routeNode = secwords.Node

func (v *routeView) Measure(c layout.Constraints) paint2d.Point {
	w := style.Dip(v.Look(), 300)
	if c.HasMaxW() {
		w = c.MaxW
	}
	n := len(v.nodes())
	h := float32(n)*v.rowH() + float32(max(n-1, 0))*v.edgeH()
	return c.Constrain(paint2d.Pt(w, h))
}

func (v *routeView) Arrange(r paint2d.Rect) { v.SetBounds(r) }

// hopInk is the colour of a hop's arrow.
func hopInk(lk style.LookAndFeel, h mailcore.RouteHop) paint2d.Color {
	in := inksOf(lk)
	switch {
	case h.TLS == mailcore.HopTLS:
		return in.good
	case h.TLS == mailcore.HopClear && !h.Inside:
		return in.bad
	}
	return in.muted
}

// hopWords are the two lines beside a hop's arrow: how, and when.
func hopWords(h mailcore.RouteHop, before time.Time) (how, when string) {
	return secwords.HopWords(h, before)
}

// laterWords is how long after the hop before, in words.
func laterWords(d time.Duration) string { return secwords.LaterWords(d) }

func (v *routeView) Paint(ctx *paint2d.Context) {
	lk := v.Look()
	in := inksOf(lk)
	f := lk.Font()
	b := v.LocalBounds()
	d := style.Dip(lk, hopDisc)
	cx := b.Min.X + d/2 + style.Dip(lk, 1)
	tx := b.Min.X + d + style.Dip(lk, hopGap)
	room := b.Max.X - tx
	fit := func(s string) string {
		if f.Advance(s) > room {
			return f.Fit(s, room)
		}
		return s
	}
	y := b.Min.Y
	nodes := v.nodes()
	for i, n := range nodes {
		c := paint2d.Pt(cx, y+v.rowH()/2)
		ctx.DrawCircle(c, d/2, paint2d.Fill(in.disc))
		ctx.DrawCircle(c, d/2, paint2d.StrokePaint(in.discEdge, style.Dip(lk, 1.25)))
		p := pictServer
		if n.Person {
			p = pictPerson
		}
		sz := d * 0.56
		drawPict(ctx, lk, p, paint2d.XYWH(c.X-sz/2, c.Y-sz/2, sz, sz), in.text)
		ty := c.Y - f.Height()/2
		name := fit(n.Name)
		f.Draw(ctx, name, paint2d.Pt(tx, ty), in.text)
		x := tx + f.Advance(name)
		for _, extra := range []string{n.IP, n.Note} {
			if extra == "" {
				continue
			}
			s := "  " + extra
			if x+f.Advance(s) > b.Max.X {
				break
			}
			f.Draw(ctx, s, paint2d.Pt(x, ty), in.muted)
			x += f.Advance(s)
		}
		y += v.rowH()
		if i == len(nodes)-1 {
			break
		}
		h := v.edges()[i]
		ink := hopInk(lk, h)
		a, z := paint2d.Pt(cx, y+style.Dip(lk, 2)), paint2d.Pt(cx, y+v.edgeH()-style.Dip(lk, 2))
		if h.Inside && h.TLS != mailcore.HopTLS {
			pen := paint2d.StrokePaint(ink, style.Dip(lk, 1.75))
			pen.Stroke.Dash = []float32{style.Dip(lk, 4), style.Dip(lk, 3)}
			ctx.DrawLine(a, z.Sub(paint2d.Pt(0, style.Dip(lk, 4))), pen)
			drawArrow(ctx, lk, z.Sub(paint2d.Pt(0, style.Dip(lk, 5))), z, ink)
		} else {
			drawArrow(ctx, lk, a, z, ink)
		}
		var before time.Time
		if i > 0 {
			before = v.hops[i-1].At
		}
		how, when := hopWords(h, before)
		if i == len(v.hops) {
			when = v.fetchWhen()
		}
		ly := y + (v.edgeH()-2*f.Height())/2
		howInk := in.text
		if ink == in.bad {
			howInk = in.bad
		}
		f.Draw(ctx, fit(how), paint2d.Pt(tx, ly), howInk)
		f.Draw(ctx, fit(when), paint2d.Pt(tx, ly+f.Height()), in.muted)
		y += v.edgeH()
	}
}

// Describe says the route for a screen reader: each server, and each hop
// in words.
func (v *routeView) Describe(n *a11y.Node) {
	n.Role = a11y.RoleLabel
	var parts []string
	nodes := v.nodes()
	edges := v.edges()
	for i, nd := range nodes {
		parts = append(parts, nd.Name)
		if i < len(edges) {
			how, _ := hopWords(edges[i], time.Time{})
			parts = append(parts, "then, "+how+", to")
		}
	}
	n.Name = "The way it came: " + strings.Join(parts, " ")
}

// routeSummary is the route chip's tone and words: the hops across the
// internet, how many had TLS. ok is false with none to say.
func routeSummary(hops []mailcore.RouteHop) (tone secTone, text string, ok bool) {
	t, text, ok := secwords.RouteSummary(hops)
	return secTone(t), text, ok
}

// routeRows are the Way it came section: the drawing, and what can be
// believed of it.
func routeRows(r mailcore.SecurityReport) []widget.Component {
	if len(r.Route) == 0 {
		return lineRows(secwords.RouteNotes(r))
	}
	return append([]widget.Component{newRouteView(r.Route, r.Fetched)}, lineRows(secwords.RouteNotes(r))...)
}
