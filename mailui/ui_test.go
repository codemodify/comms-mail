package mailui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/comms-mail/mailcore"
	"goframework.io/desktop-ui"
	"goframework.io/desktop-ui-widgets"
	"goframework.io/desktop-ui/layout"
	"goframework.io/desktop-ui/platform"
	"goframework.io/desktop-ui/style"
	"goframework.io/desktop-ui/widget"
	"goframework.io/graphics-paint2d"
)

func TestMailAppPaints(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	PrepareShot(w, -1)
	a.PumpOnce()

	var tables, trees, areas, bars, menus int
	widget.Walk(mailTree(w), func(c widget.Component) {
		switch c.(type) {
		case *widgets.TableView:
			tables++
		case *widgets.TreeView:
			trees++
		case *widgets.TextArea:
			areas++
		case *widgets.StatusBar:
			bars++
		case *widgets.MenuButton:
			menus++
		}
	})
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && tv.CellText != nil && tv.RowCount > 0 {
			subj := tv.CellText(0, colTopic)
			t.Logf("row0 subject %q selected=%d rows=%d", subj, tv.Selected, tv.RowCount)
			if subj == "" {
				t.Error("empty first subject")
			}
		}
	})
	if tables < 1 || trees < 1 || areas < 1 || menus < 1 {
		t.Fatalf("chrome table=%d tree=%d area=%d status=%d menu=%d", tables, trees, areas, bars, menus)
	}
	if bars != 0 {
		t.Fatalf("status bar should be hidden, got %d", bars)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "mail.png")
	if err := w.WritePNG(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < 2000 {
		t.Fatalf("png too small: %d", st.Size())
	}
	w.Close()
}

func TestMailHiDPIResizeStable(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Scale: 2, Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var table *widgets.TableView
	var tree *widgets.TreeView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && table == nil {
			table = tv
		}
		if tr, ok := c.(*widgets.TreeView); ok && tree == nil {
			tree = tr
		}
	})
	if table == nil || tree == nil {
		t.Fatal("missing table/tree")
	}
	font0 := table.Look().Font().Size
	row0 := table.Look().Metrics().RowH
	fit := style.FittedRowHeight(table.Look(), table.RowHeight)
	if font0 < 20 || fit < table.Look().Font().Height() {
		t.Fatalf("hidpi font %v row metric %v fitted %v", font0, row0, fit)
	}

	w.Inject(platform.Event{Kind: platform.EventResize, Width: 900, Height: 620})
	a.PumpOnce()
	w.Inject(platform.Event{Kind: platform.EventResize, Width: 1400, Height: 900})
	a.PumpOnce()
	w.Inject(platform.Event{Kind: platform.EventResize, Width: 1100, Height: 700})
	a.PumpOnce()

	if table.Look().Font().Size != font0 {
		t.Fatalf("font exploded %v -> %v", font0, table.Look().Font().Size)
	}
	if table.Look().Metrics().RowH != row0 {
		t.Fatalf("row metric %v -> %v", row0, table.Look().Metrics().RowH)
	}
	if tree.Look().Font().Size != font0 {
		t.Fatalf("tree font exploded %v", tree.Look().Font().Size)
	}
	w.Close()
}

func TestMailSubjectColumnFillsThreadPane(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && len(tv.Columns) >= 5 && table == nil {
			table = tv
		}
	})
	if table == nil {
		t.Fatal("thread table")
	}
	ws := table.ColumnWidths()
	if len(ws) != colWhen+1 {
		t.Fatalf("cols %v", ws)
	}
	subj := ws[colTopic]
	if subj < 200 {
		t.Fatalf("topic column too narrow at 1280: %v (all %v) table=%v", subj, ws, table.LocalBounds().Dx())
	}
	sum := float32(0)
	for _, x := range ws {
		sum += x
	}
	// Columns fill the rows area: the table minus the scrollbar gutter, so
	// the When column never runs under the bar.
	if d := sum - table.RowsWidth(); d > 1 || d < -1 {
		t.Fatalf("columns %v sum %v != rows %v (table %v)", ws, sum, table.RowsWidth(), table.LocalBounds().Dx())
	}
	if table.MaxOffset() > 0 && table.RowsWidth() >= table.LocalBounds().Dx() {
		t.Fatalf("rows %v should leave a scrollbar gutter in table %v", table.RowsWidth(), table.LocalBounds().Dx())
	}
	w.Inject(platform.Event{Kind: platform.EventResize, Width: 1100, Height: 720})
	a.PumpOnce()
	ws = table.ColumnWidths()
	if ws[colTopic] < 160 {
		t.Fatalf("topic after resize %v (all %v)", ws[colTopic], ws)
	}
	w.Close()
}

func TestComposeAppPaints(t *testing.T) {
	sock, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	a := ui.New(ui.Options{Look: style.LightLook(), Headless: true})
	w, err := OpenCompose(a, cli, ComposeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a.PumpOnce()
	var body *widgets.TextArea
	widget.Walk(mailTree(w), func(c widget.Component) {
		if ta, ok := c.(*widgets.TextArea); ok && !ta.ReadOnly {
			body = ta
		}
	})
	if body == nil {
		t.Fatal("compose body should be an editable TextArea")
	}
	if body.ReadOnly {
		t.Fatal("compose must stay editable")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.png")
	if err := w.WritePNG(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < 1000 {
		t.Fatalf("compose png too small: %d", st.Size())
	}
	w.Close()
}

func TestMailPreviewReadOnlyAndListClamp(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	PrepareShot(w, -1)
	a.PumpOnce()

	var table *widgets.TableView
	var views []*widgets.TextArea
	var splits []*widgets.Splitter
	widget.Walk(mailTree(w), func(c widget.Component) {
		switch t := c.(type) {
		case *widgets.TableView:
			if len(t.Columns) >= 5 && table == nil {
				table = t
			}
		case *widgets.TextArea:
			views = append(views, t)
		case *widgets.Splitter:
			splits = append(splits, t)
		}
	})
	if table == nil {
		t.Fatal("thread table")
	}
	if len(views) < 1 {
		t.Fatal("message TextView")
	}
	for _, ta := range views {
		if !ta.ReadOnly {
			t.Fatalf("mail view TextArea must be ReadOnly, got editable %q", ta.Placeholder)
		}
		before := ta.Text
		if ta.TextInput('Z') {
			t.Fatal("preview accepted typing")
		}
		if ta.Text != before {
			t.Fatalf("preview mutated %q -> %q", before, ta.Text)
		}
	}

	for i := 0; i < 80; i++ {
		table.MouseWheel(widget.MouseEvent{Scroll: paint2d.Pt(0, 40)})
	}
	if table.OffsetY > table.MaxOffset()+0.5 {
		t.Fatalf("thread list scrolled past end offset=%v max=%v", table.OffsetY, table.MaxOffset())
	}
	if table.MaxOffset() > 0 && table.OffsetY != table.MaxOffset() {
		t.Fatalf("wheel spam should pin to max, offset=%v max=%v", table.OffsetY, table.MaxOffset())
	}

	if len(splits) == 0 {
		t.Fatal("expected splitters")
	}
	for _, s := range splits {
		a, b := s.PaneA(), s.PaneB()
		if a.Overlaps(b) {
			t.Fatalf("splitter panes overlap A=%+v B=%+v", a, b)
		}
		pa, pb := s.PaneA(), s.PaneB()
		var sash, mid paint2d.Point
		if s.Axis == widgets.SplitColumns {
			sash = paint2d.Pt((pa.Max.X+pb.Min.X)*0.5, 8)
			mid = paint2d.Pt(s.LocalBounds().Dx()*0.75, 8)
		} else {
			sash = paint2d.Pt(8, (pa.Max.Y+pb.Min.Y)*0.5)
			mid = paint2d.Pt(8, s.LocalBounds().Dy()*0.75)
		}
		s.MousePress(widget.MouseEvent{Pos: sash, Button: platform.ButtonLeft})
		s.MouseMove(widget.MouseEvent{Pos: mid, Button: platform.ButtonLeft})
		s.MouseRelease(widget.MouseEvent{Pos: mid})
		a, b = s.PaneA(), s.PaneB()
		if a.Overlaps(b) {
			t.Fatalf("after drag overlap A=%+v B=%+v", a, b)
		}
	}
	w.Close()
}

func TestWriteScreenshotsDistinct(t *testing.T) {
	dir := t.TempDir()
	if err := WriteScreenshots(dir); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]string{}
	names := ScreenshotNames
	if _, aqua := style.LoadTheme("aqua"); aqua {
		names = append(names, "mail.png") // the README's, in Aqua
	} else if _, err := os.Stat(filepath.Join(dir, "mail.png")); err == nil {
		t.Fatal("mail.png written without the Aqua theme in the build")
	}
	for _, name := range names {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if st.Size() < 200 {
			t.Fatalf("%s too small: %d", name, st.Size())
		}
		if other, ok := seen[st.Size()]; ok {
			t.Fatalf("%s same size as %s (%d) — likely duplicate", name, other, st.Size())
		}
		seen[st.Size()] = name
	}
}

func TestFolderTreeOmitsVirtualSections(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var tree *widgets.TreeView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tr, ok := c.(*widgets.TreeView); ok && tree == nil {
			tree = tr
		}
	})
	if tree == nil {
		t.Fatal("missing tree")
	}
	var walk func([]*widgets.TreeNode)
	walk = func(nodes []*widgets.TreeNode) {
		for _, n := range nodes {
			if n == nil {
				continue
			}
			if n.Label == "Unified Folders" || n.Label == "Smart Folders" || n.Label == "Categories" {
				t.Fatalf("removed section still in tree: %q", n.Label)
			}
			walk(n.Children)
		}
	}
	walk(tree.Roots)
	assertOutboxPinnedBottom(t, mailTree(w))

	banned := []string{"Unified Inbox", "New Smart Folder", "Smart Folders", "Move sender to Primary"}
	widget.Walk(mailTree(w), func(c widget.Component) {
		mb, ok := c.(*widgets.MenuBar)
		if !ok {
			return
		}
		for _, m := range mb.Menus() {
			for _, it := range m.Items {
				for _, bad := range banned {
					if it.Text == bad {
						t.Fatalf("menu still has %q", bad)
					}
				}
			}
		}
	})
	w.Close()
}

func TestSelectAccountKeepsInboxList(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var tree *widgets.TreeView
	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tr, ok := c.(*widgets.TreeView); ok && tree == nil {
			tree = tr
		}
		if tv, ok := c.(*widgets.TableView); ok && table == nil {
			table = tv
		}
	})
	if tree == nil || table == nil {
		t.Fatal("missing table/tree")
	}
	if table.RowCount < 1 {
		t.Fatal("inbox should show messages")
	}
	var acct *widgets.TreeNode
	for _, n := range tree.Roots {
		if n == nil {
			continue
		}
		if id, ok := n.Data.(string); ok && id != "" && id != mailcore.AccountTags {
			acct = n
			break
		}
	}
	if acct == nil {
		t.Fatal("no account node")
	}
	before := table.RowCount
	if tree.OnSelect != nil {
		tree.OnSelect(acct)
	}
	a.PumpOnce()
	if table.RowCount == 0 {
		t.Fatalf("selecting account wiped the list (had %d)", before)
	}
	if !table.Visible() {
		t.Fatal("thread list hidden after account select")
	}
	w.Close()
}

func TestClickUnreadKeepsList(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && table == nil {
			table = tv
		}
	})
	if table == nil || table.RowCount < 1 {
		t.Fatal("thread table")
	}
	unread := -1
	for i := 0; i < table.RowCount; i++ {
		if table.CellBold != nil && table.CellBold(i, 2) {
			unread = i
			break
		}
	}
	if unread < 0 {
		unread = 0
	}
	before := table.RowCount
	if table.OnSelect != nil {
		table.OnSelect(unread)
	}
	a.PumpOnce()
	if table.RowCount == 0 {
		t.Fatal("clicking a message wiped the list")
	}
	if table.RowCount != before {
		t.Fatalf("row count %d -> %d after click", before, table.RowCount)
	}
	w.Close()
}

func TestHiddenFromFolderTree(t *testing.T) {
	if !mailcore.HiddenFromFolderTree(mailcore.FolderUnifiedInbox) || !mailcore.HiddenFromFolderTree(mailcore.FolderUnifiedUnread) {
		t.Fatal("unified")
	}
	if !mailcore.HiddenFromFolderTree(mailcore.FolderCatPrimary) || !mailcore.HiddenFromFolderTree(mailcore.FolderID("smart/sf-invoices")) {
		t.Fatal("cat/smart")
	}
	if !mailcore.HiddenFromFolderTree(mailcore.FolderVIP) {
		t.Fatal("VIP folder should be hidden from the tree")
	}
	if mailcore.HiddenFromFolderTree(mailcore.FolderOutbox) || mailcore.HiddenFromFolderTree(mailcore.TagFolderID("Work")) {
		t.Fatal("outbox/tag should stay")
	}
}

func TestMailChromeHidesStatusBarAndVIPFolder(t *testing.T) {
	isolateConfig(t)
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	var bars, titles int
	var vipNode bool
	var split *widgets.Splitter
	widget.Walk(mailTree(w), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.StatusBar:
			bars++
		case *widgets.TitleBar:
			titles++
		case *widgets.Splitter:
			if split == nil {
				split = v
			}
		case *widgets.TreeView:
			var walk func([]*widgets.TreeNode)
			walk = func(nodes []*widgets.TreeNode) {
				for _, n := range nodes {
					if n == nil {
						continue
					}
					if id, ok := n.Data.(mailcore.FolderID); ok && id == mailcore.FolderVIP {
						vipNode = true
					}
					if n.Label == "VIP" || strings.HasPrefix(n.Label, "VIP (") {
						vipNode = true
					}
					walk(n.Children)
				}
			}
			walk(v.Roots)
		}
	})
	if bars != 0 {
		t.Fatalf("status bar widgets=%d", bars)
	}
	if titles != 0 {
		t.Fatalf("path/subtitle TitleBar should be gone, got %d", titles)
	}
	if vipNode {
		t.Fatal("VIP folder still in the sidebar tree")
	}
	assertNoUnreadFolderFooter(t, mailTree(w))
	if split == nil {
		t.Fatal("splitter")
	}
	w.Close()
}

func TestMailCollapsedTagsDoesNotStealOutbox(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	var tree *widgets.TreeView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if v, ok := c.(*widgets.TreeView); ok && tree == nil {
			tree = v
		}
	})
	if tree == nil {
		t.Fatal("folder tree")
	}
	filters := findTreeLabel(tree.Roots, "Tags")
	if filters == nil {
		t.Fatal("Tags")
	}
	tree.Toggle(filters)
	if filters.Expanded {
		t.Fatal("Tags should collapse")
	}
	_, pin := mailSidebarTrees(mailTree(w))
	if pin == nil || pin.OnSelect == nil || len(pin.Roots) == 0 {
		t.Fatal("Outbox pin")
	}
	pin.OnSelect(pin.Roots[0])
	a.PumpOnce()
	filters = findTreeLabel(tree.Roots, "Tags")
	if filters == nil {
		t.Fatal("Tags after rebuild")
	}
	if filters.Expanded {
		t.Fatal("Outbox click re-opened Tags (rebuild lost collapse, or hit-test stole the row)")
	}
	_, pin = mailSidebarTrees(mailTree(w))
	if pin == nil || pin.Selected == nil || !strings.HasPrefix(pin.Selected.Label, "Outbox") {
		label := ""
		if pin != nil && pin.Selected != nil {
			label = pin.Selected.Label
		}
		t.Fatalf("selected %q want Outbox", label)
	}
	w.Close()
}

func findTreeLabel(nodes []*widgets.TreeNode, label string) *widgets.TreeNode {
	var found *widgets.TreeNode
	var walk func([]*widgets.TreeNode)
	walk = func(ns []*widgets.TreeNode) {
		for _, n := range ns {
			if n == nil || found != nil {
				continue
			}
			if n.Label == label {
				found = n
				return
			}
			walk(n.Children)
		}
	}
	walk(nodes)
	return found
}

func visibleTreeRows(roots []*widgets.TreeNode) []*widgets.TreeNode {
	var out []*widgets.TreeNode
	var walk func([]*widgets.TreeNode)
	walk = func(nodes []*widgets.TreeNode) {
		for _, n := range nodes {
			if n == nil {
				continue
			}
			out = append(out, n)
			if n.Expanded {
				walk(n.Children)
			}
		}
	}
	walk(roots)
	return out
}

func walkAll(c widget.Component, fn func(widget.Component)) {
	if c == nil {
		return
	}
	fn(c)
	for _, ch := range c.Children() {
		walkAll(ch, fn)
	}
}

func assertTagsTree(t *testing.T, tree *widgets.TreeView) {
	t.Helper()
	if tree == nil {
		t.Fatal("folder tree")
	}
	var filters *widgets.TreeNode
	for _, n := range tree.Roots {
		if n == nil {
			continue
		}
		if n.Label == "Filters" {
			t.Fatal("sidebar Filters node should be renamed Tags")
		}
		if n.Label == "Tags" || n.Data == mailcore.AccountTags {
			filters = n
		}
	}
	if filters == nil || filters.Label != "Tags" {
		t.Fatal("Tags missing from the tree")
	}
	want := mailcore.TagNames(mailcore.DefaultTags())
	ban := []string{"From", "To", "Subject", "Body"}
	got := make([]string, 0, len(filters.Children))
	seen := map[string]bool{}
	for _, n := range filters.Children {
		if n == nil {
			continue
		}
		label := strings.TrimPrefix(n.Label, "• ")
		if i := strings.Index(label, " ("); i > 0 {
			label = label[:i]
		}
		got = append(got, label)
		seen[label] = true
	}
	for _, name := range want {
		if !seen[name] {
			t.Fatalf("Tags tree missing %q (got %v)", name, got)
		}
	}
	for _, name := range ban {
		if seen[name] {
			t.Fatalf("Tags tree still has %q", name)
		}
	}
}

func assertFetchWriteIconsPaint(t *testing.T, bar *widgets.ToolBar) {
	t.Helper()
	if bar == nil {
		t.Fatal("left toolbar")
	}
	fetch := widgets.NewToolBar(widgets.ToolIconBtn(style.IconDownload, "Fetch", nil))
	write := widgets.NewToolBar(widgets.ToolIconBtn(style.IconPen, "Write", nil))
	if bar.Host() != nil {
		fetch.SetHost(bar.Host())
		write.SetHost(bar.Host())
	}
	fetchImg := rasterToolBar(fetch)
	writeImg := rasterToolBar(write)
	fetchInk := toolIconContrast(fetch, fetchImg)
	writeInk := toolIconContrast(write, writeImg)
	if fetchInk < 8 {
		t.Fatalf("Fetch download icon has no ink (%d)", fetchInk)
	}
	if writeInk < 8 {
		t.Fatalf("Write pen icon has no ink (%d)", writeInk)
	}
	if toolIconMaskDiff(fetch, fetchImg, write, writeImg) < 8 {
		t.Fatal("Fetch download and Write pen glyphs should differ")
	}
}

func rasterToolBar(tb *widgets.ToolBar) *paint2d.Image {
	sz := tb.Measure(layout.Unbounded())
	h := sz.Y
	if h < 36 {
		h = 36
	}
	tb.Arrange(paint2d.XYWH(0, 0, sz.X, h))
	img := paint2d.NewImage(int(sz.X)+4, int(h)+4)
	tb.Paint(paint2d.NewContext(img))
	return img
}

func toolIconBox(tb *widgets.ToolBar) (x0, y0, x1, y1 int) {
	r := tb.ItemRect(0)
	pad, side, _ := style.ToolButtonChromeFor(tb.Look(), r.Dy())
	x0 = int(r.Min.X + pad)
	y0 = int(r.Min.Y + (r.Dy()-side)*0.5)
	return x0, y0, x0 + int(side), y0 + int(side)
}

func toolIconContrast(tb *widgets.ToolBar, img *paint2d.Image) int {
	br, bg, bb := styleRGB8(tb.Look().Palette().SurfaceAlt)
	x0, y0, x1, y1 := toolIconBox(tb)
	n := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if x < 0 || y < 0 || x >= img.Width || y >= img.Height {
				continue
			}
			r, g, b, _ := img.PremulAt(x, y)
			if chanDelta(r, br)+chanDelta(g, bg)+chanDelta(b, bb) > 80 {
				n++
			}
		}
	}
	return n
}

func toolIconMaskDiff(a *widgets.ToolBar, ai *paint2d.Image, b *widgets.ToolBar, bi *paint2d.Image) int {
	ax0, ay0, ax1, ay1 := toolIconBox(a)
	bx0, by0, _, _ := toolIconBox(b)
	w, h := ax1-ax0, ay1-ay0
	diff := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ar, ag, ab, _ := ai.PremulAt(ax0+x, ay0+y)
			br, bg, bb, _ := bi.PremulAt(bx0+x, by0+y)
			if chanDelta(ar, br)+chanDelta(ag, bg)+chanDelta(ab, bb) > 40 {
				diff++
			}
		}
	}
	return diff
}

func chanDelta(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func styleRGB8(c paint2d.Color) (r, g, b uint8) {
	return uint8(c.R*255 + 0.5), uint8(c.G*255 + 0.5), uint8(c.B*255 + 0.5)
}

func parentRow(c widget.Component) *widgets.FlexBox {
	for p := c.Parent(); p != nil; p = p.Parent() {
		f, ok := p.(*widgets.FlexBox)
		if !ok {
			continue
		}
		if f.Spec.Axis == layout.AxisHorizontal {
			return f
		}
	}
	return nil
}

func TestMailChromeHasNoSidebarAccountPicker(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var split *widgets.Splitter
	var tree *widgets.TreeView
	var prefs bool
	widget.Walk(mailTree(w), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.Splitter:
			if split == nil {
				split = v
			}
		case *widgets.TreeView:
			if tree == nil {
				tree = v
			}
		case *widgets.Label:
			if v.Title && (v.Text == "Folders" || v.Text == "Account" || v.Text == "Tags") {
				t.Fatalf("sidebar section header still present: %q", v.Text)
			}
		}
	})
	for _, it := range appMenuRows(t, a, w) {
		if it == nil {
			continue
		}
		if label, _, _ := widgets.ParseMnemonic(it.Text); label == "Settings" && it.OnClick != nil {
			prefs = true
		}
	}
	if split == nil {
		t.Fatal("splitter")
	}
	widget.Walk(split, func(c widget.Component) {
		if _, ok := c.(*widgets.ComboBox); ok {
			t.Fatal("account ComboBox still in the sidebar splitter")
		}
	})
	if tree == nil {
		t.Fatal("folder tree")
	}
	var acctNode, tagsNode bool
	for _, n := range tree.Roots {
		if n == nil {
			continue
		}
		if id, ok := n.Data.(string); ok && id != "" && id != mailcore.AccountTags {
			acctNode = true
		}
		if n.Label == "Filters" {
			t.Fatal("sidebar Filters node should be renamed Tags")
		}
		if n.Label == "Tags" || n.Data == mailcore.AccountTags {
			tagsNode = true
		}
	}
	if !acctNode {
		t.Fatal("account folders missing from the tree")
	}
	if !tagsNode {
		t.Fatal("Tags missing from the tree")
	}
	if !prefs {
		t.Fatal("M → Settings missing")
	}
	w.Close()
}

func TestMailChromeHasNoActiveFilterBanner(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	var tree *widgets.TreeView
	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.TableView:
			if table == nil {
				table = v
			}
		case *widgets.TreeView:
			if tree == nil {
				tree = v
			}
		}
	})
	if table == nil {
		t.Fatal("thread table")
	}
	if tree == nil || tree.OnSelect == nil {
		t.Fatal("Tags tree")
	}
	assertNoFilterBanner(t, mailTree(w))

	before := table.RowCount
	runSearch(t, a, w, "lunch", false)
	assertNoFilterBanner(t, mailTree(w))
	if table.RowCount <= 0 || table.RowCount > before {
		t.Fatalf("quick filter should narrow the list, rows=%d before=%d", table.RowCount, before)
	}

	runSearch(t, a, w, "", false)
	assertNoFilterBanner(t, mailTree(w))
	if table.RowCount != before {
		t.Fatalf("emptying quick filter should restore the list, rows=%d want %d", table.RowCount, before)
	}

	unread := findFilterPin(tree, "Unread")
	if unread == nil {
		t.Fatal("Unread pin missing from Tags tree")
	}
	tree.OnSelect(unread)
	a.PumpOnce()
	assertNoFilterBanner(t, mailTree(w))
	if table.RowCount <= 0 || table.RowCount > before {
		t.Fatalf("Unread pin should narrow the list, rows=%d before=%d", table.RowCount, before)
	}
	unread = findFilterPin(tree, "Unread")
	if unread == nil {
		t.Fatal("Unread pin missing after toggle")
	}
	tree.OnSelect(unread)
	a.PumpOnce()
	assertNoFilterBanner(t, mailTree(w))
	w.Close()
}

func findFilterPin(tree *widgets.TreeView, name string) *widgets.TreeNode {
	if tree == nil {
		return nil
	}
	var found *widgets.TreeNode
	var walk func([]*widgets.TreeNode)
	walk = func(nodes []*widgets.TreeNode) {
		for _, n := range nodes {
			if n == nil || found != nil {
				continue
			}
			if _, ok := n.Data.(filterPin); ok && strings.TrimPrefix(n.Label, "• ") == name {
				found = n
				return
			}
			walk(n.Children)
		}
	}
	walk(tree.Roots)
	return found
}

func assertNoFilterBanner(t *testing.T, root widget.Component) {
	t.Helper()
	widget.Walk(root, func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.Button:
			if v.Text == "Clear filter" {
				t.Fatal("Clear filter button still above the message list")
			}
		case *widgets.Label:
			if strings.Contains(v.Text, "Filter on") ||
				strings.Contains(v.Text, "No messages match this filter") ||
				v.Text == "This folder is empty." {
				t.Fatalf("active-filter banner still present: %q", v.Text)
			}
		}
	})
}

func TestMailColumnsTopicWhoWhen(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && table == nil {
			table = tv
		}
	})
	if table == nil {
		t.Fatal("thread table")
	}
	// The mark columns are headed by icons, not characters.
	want := []string{"", "", "", "Topic", "Who", "When"}
	icons := []style.ToolIcon{style.IconStar, style.IconAttach, style.IconMail}
	if len(table.Columns) != len(want) {
		t.Fatalf("columns %d %v", len(table.Columns), titlesOf(table))
	}
	for i, title := range want {
		if table.Columns[i].Title != title {
			t.Fatalf("col %d %q want %q", i, table.Columns[i].Title, title)
		}
		if i < len(icons) && table.Columns[i].Icon != icons[i] {
			t.Fatalf("col %d icon %v want %v", i, table.Columns[i].Icon, icons[i])
		}
	}
	w.Close()
}

func titlesOf(tv *widgets.TableView) []string {
	out := make([]string, len(tv.Columns))
	for i, c := range tv.Columns {
		out[i] = c.Title
	}
	return out
}

func TestMailStarRendersAfterToggle(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	var table *widgets.TableView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TableView); ok && table == nil {
			table = tv
		}
	})
	if table == nil || table.CellIcon == nil || table.RowCount < 1 {
		t.Fatal("thread table")
	}
	starOf := func(row int) style.ToolIcon {
		icon, _ := table.CellIcon(row, colStar)
		return icon
	}
	row := -1
	for i := 0; i < table.RowCount; i++ {
		if starOf(i) == style.IconNone {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("no unstarred row")
	}
	table.Selected = row
	if table.OnSelect != nil {
		table.OnSelect(row)
	}
	if table.OnContext == nil {
		t.Fatal("thread context menu")
	}
	table.OnContext(row, paint2d.Pt(10, 10))
	a.PumpOnce()
	pop, ok := w.Popup().(*widgets.PopupMenu)
	if !ok || pop == nil {
		t.Fatal("context menu Star")
	}
	var star func()
	for _, it := range pop.Items {
		if it != nil && it.Text == "Star" && it.OnClick != nil {
			star = it.OnClick
		}
	}
	if star == nil {
		t.Fatal("context menu Star")
	}
	star()
	a.PumpOnce()
	if got := starOf(row); got != style.IconStarFilled {
		t.Fatalf("after star the cell's icon is %v", got)
	}
	if got := table.CellText(row, colStar); got != "" {
		t.Fatalf("the star is text %q, not an icon", got)
	}
	img := paint2d.NewImage(32, 28)
	ctx := paint2d.NewContext(img)
	lk := table.Look()
	style.DrawToolIcon(ctx, paint2d.XYWH(4, 4, 20, 20), style.IconStarFilled, starColor, style.IconSetOf(lk))
	if ink := cellInk(img, 0, 26); ink < 8 {
		t.Fatalf("star icon missing in 28px cell, ink=%d", ink)
	}
	star()
	a.PumpOnce()
	if got := starOf(row); got != style.IconNone {
		t.Fatalf("after unstar the cell's icon is %v", got)
	}
	w.Close()
}

func TestMailAttachmentSelectOpenSaveAs(t *testing.T) {
	t.Setenv("COMMS_MAIL_NO_OPEN", "1")
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()

	// One bar — Open, Save As, Save All — acting on the selected
	// attachment; the rows are just the attachments.
	hits, opens, saves, saveAll := findAttachChrome(mailTree(w))
	if len(hits) < 2 || len(opens) != 1 || len(saves) != 1 {
		t.Fatalf("attachment chrome hits=%d open=%d saveAs=%d", len(hits), len(opens), len(saves))
	}
	if saveAll == nil || !saveAll.Enabled() || saveAll.OnClick == nil {
		t.Fatal("Save All should sit in the attachment toolbar and be enabled")
	}
	if !opens[0].Enabled() || !saves[0].Enabled() || !hits[0].Selected {
		t.Fatal("Open and Save As should act on the first attachment until another is picked")
	}

	before := globMailOpenDirs()
	if hits[1].OnPress == nil {
		t.Fatal("attachment row press")
	}
	hits[1].OnPress()
	a.PumpOnce()
	if !hits[1].Selected || hits[0].Selected {
		t.Fatal("single click should select that row only")
	}
	if n := globMailOpenDirs(); len(n) != len(before) {
		t.Fatalf("single click opened a part: before=%d after=%d", len(before), len(n))
	}

	hits[1].OnPress()
	a.PumpOnce()
	afterOpen := globMailOpenDirs()
	if len(afterOpen) <= len(before) {
		t.Fatal("double click should Open (messages.openPart cache)")
	}

	beforeBtn := globMailOpenDirs()
	opens[0].OnClick()
	a.PumpOnce()
	if n := globMailOpenDirs(); len(n) <= len(beforeBtn) {
		t.Fatal("Open should call messages.openPart for the selected attachment")
	}

	hits[0].OnPress() // select the first again for Save As
	a.PumpOnce()
	dest := filepath.Join(t.TempDir(), "mail-shortcuts.txt")
	saves[0].OnClick()
	a.PumpOnce()
	// Save As starts in the Downloads folder, or home (the owner,
	// 2026-11-18), as the TUI's does; it used to be the system's temp folder.
	if got := dialogPath(w); got != filepath.Join(widgets.SaveFolder(), "mail-shortcuts.txt") {
		t.Errorf("Save As starts at %q, want %q", got, filepath.Join(widgets.SaveFolder(), "mail-shortcuts.txt"))
	}
	if err := confirmFileDialog(t, w, dest); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("saved file: %v", err)
	}
	if !strings.Contains(string(raw), "mail-shortcuts.txt") {
		t.Fatalf("saved bytes %q", raw)
	}

	// Saving over it asks first: No keeps the file and the dialog, Yes
	// replaces it.
	if err := os.WriteFile(dest, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	saves[0].OnClick()
	a.PumpOnce()
	if err := confirmFileDialog(t, w, dest); err != nil {
		t.Fatal(err)
	}
	a.PumpOnce()
	if !answerReplace(w, "No") {
		t.Fatal("Save As over a file there did not ask")
	}
	a.PumpOnce()
	if b, _ := os.ReadFile(dest); string(b) != "kept" {
		t.Fatalf("No replaced the file: %q", b)
	}
	if err := confirmFileDialog(t, w, dest); err != nil {
		t.Fatalf("No closed the dialog: %v", err)
	}
	a.PumpOnce()
	if !answerReplace(w, "Yes") {
		t.Fatal("the second Save did not ask")
	}
	a.PumpOnce()
	if b, _ := os.ReadFile(dest); !strings.Contains(string(b), "mail-shortcuts.txt") {
		t.Fatalf("Yes did not replace the file: %q", b)
	}

	dir := t.TempDir()
	saveAll.OnClick()
	a.PumpOnce()
	if got := dialogPath(w); got != widgets.SaveFolder() {
		t.Errorf("Save All starts at %q, want %q", got, widgets.SaveFolder())
	}
	if err := confirmFileDialog(t, w, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mail-shortcuts.txt", "desktop-ui-v004.png"} {
		p := filepath.Join(dir, name)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("Save All %s: %v", name, err)
		}
		if !strings.Contains(string(b), name) {
			t.Fatalf("Save All bytes %s %q", name, b)
		}
	}
	w.Close()
}

func TestAttachFileNameHelpers(t *testing.T) {
	if got := mailcore.AttachFileName("../x/mail-shortcuts.txt"); got != "mail-shortcuts.txt" {
		t.Fatalf("base %q", got)
	}
	if got := mailcore.AttachFileName(".."); got != "attachment" {
		t.Fatalf("dotdot %q", got)
	}
	used := map[string]int{}
	if got := uniqueFileName("a.txt", used); got != "a.txt" {
		t.Fatalf("first %q", got)
	}
	if got := uniqueFileName("a.txt", used); got != "a-01.txt" {
		t.Fatalf("second %q", got)
	}
	if got := uniqueFileName("a.tar.gz", used); got != "a.tar.gz" {
		t.Fatalf("archive %q", got)
	}
	if got := uniqueFileName("a.tar.gz", used); got != "a-01.tar.gz" {
		t.Fatalf("archive second %q", got)
	}
	dir := t.TempDir()
	got, err := saveAllDir(filepath.Join(dir, "nested-folder"))
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(got); err != nil || !st.IsDir() {
		t.Fatalf("saveAllDir create: %s %v", got, err)
	}
	file := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	parent, err := saveAllDir(file)
	if err != nil || parent != dir {
		t.Fatalf("saveAllDir file -> parent: %q %v", parent, err)
	}
}

func findAttachChrome(root widget.Component) (hits []*attachHit, opens, saves []*widgets.ToolButton, saveAll *widgets.ToolButton) {
	widget.Walk(root, func(c widget.Component) {
		switch v := c.(type) {
		case *attachHit:
			hits = append(hits, v)
		case *widgets.ToolButton:
			switch v.Text {
			case "Open":
				opens = append(opens, v)
			case "Save":
				saves = append(saves, v)
			case "Save All":
				saveAll = v
			}
		}
	})
	return
}

func confirmFileDialog(t *testing.T, w *ui.Window, path string) error {
	t.Helper()
	if w.Overlay() == nil {
		return fmt.Errorf("file dialog overlay")
	}
	var pathField *widgets.TextField
	var confirm *widgets.Button
	widget.Walk(w.Overlay(), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.TextField:
			if pathField == nil {
				pathField = v
			}
		case *widgets.Button:
			if v.Text == "Save" || v.Text == "Choose" {
				confirm = v
			}
		}
	})
	if pathField == nil || confirm == nil || confirm.OnClick == nil {
		return fmt.Errorf("dialog path/Save or Choose")
	}
	pathField.SetText(path)
	confirm.OnClick()
	return nil
}

// dialogPath is what the file dialog's path field says.
func dialogPath(w *ui.Window) string {
	text := ""
	if w.Overlay() == nil {
		return text
	}
	widget.Walk(w.Overlay(), func(c widget.Component) {
		if v, ok := c.(*widgets.TextField); ok && text == "" {
			text = v.Text
		}
	})
	return text
}

// answerReplace presses the replace question's button named answer, and
// reports whether the question was up.
func answerReplace(w *ui.Window, answer string) bool {
	if w.Overlay() == nil {
		return false
	}
	asked := false
	var button *widgets.Button
	widget.Walk(w.Overlay(), func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.Label:
			asked = asked || strings.Contains(v.Text, "is there already. Replace it?")
		case *widgets.Button:
			if v.Text == answer {
				button = v
			}
		}
	})
	if !asked || button == nil || button.OnClick == nil {
		return false
	}
	button.OnClick()
	return true
}

func globMailOpenDirs() []string {
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "uitk-mail-*"))
	return matches
}

func TestOrderFolderChildrenOutboxLast(t *testing.T) {
	got := orderFolderChildren([]mailcore.Folder{
		{Name: "Outbox", ID: mailcore.FolderOutbox, Kind: mailcore.FolderCustom},
		{Name: "Projects", Kind: mailcore.FolderCustom},
		{Name: "Inbox", Kind: mailcore.FolderInbox},
		{Name: "Trash", Kind: mailcore.FolderTrash},
		{Name: "Junk", Kind: mailcore.FolderJunk},
		{Name: "Archive", Kind: mailcore.FolderArchive},
		{Name: "Drafts", Kind: mailcore.FolderDrafts},
		{Name: "Sent", Kind: mailcore.FolderSent},
	})
	want := []string{"Inbox", "Drafts", "Sent", "Archive", "Junk", "Trash", "Projects", "Outbox"}
	if len(got) != len(want) {
		t.Fatalf("len %d want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Name != want[i] {
			t.Fatalf("pos %d: got %q want %q", i, got[i].Name, want[i])
		}
	}
	named := orderFolderChildren([]mailcore.Folder{
		{Name: "Outbox", Kind: mailcore.FolderCustom},
		{Name: "Inbox", Kind: mailcore.FolderInbox},
		{Name: "Notes", Kind: mailcore.FolderCustom},
	})
	if named[len(named)-1].Name != "Outbox" {
		t.Fatalf("named Outbox not last: %#v", named)
	}
}

func TestMailMessageSourceShowsRFC822(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	PrepareShot(w, -1)
	a.PumpOnce()

	var tabs *widgets.TabView
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TabView); ok && tabs == nil {
			tabs = tv
		}
	})
	if tabs == nil {
		t.Fatal("preview tabs")
	}
	tabs.Select(readerTabSource)
	a.PumpOnce()
	var sourceTab *widgets.TextArea
	widget.Walk(mailTree(w), func(c widget.Component) {
		if ta, ok := c.(*widgets.TextArea); ok && ta.Mono && ta.ReadOnly {
			sourceTab = ta
		}
	})
	if sourceTab == nil || !strings.Contains(sourceTab.Text, "MIME-Version:") {
		t.Fatalf("Source tab missing RFC822: %q", textPreview(sourceTab))
	}
	if strings.Contains(sourceTab.Text, "X-Flag:") {
		t.Fatal("Source tab used reconstructed headers")
	}

	w.Inject(platform.Event{Kind: platform.EventKeyDown, Key: platform.KeyU, Mods: platform.ModCtrl})
	a.PumpOnce()
	var srcWin *ui.Window
	for _, win := range a.Windows() {
		if win == w {
			continue
		}
		var body *widgets.TextArea
		widget.Walk(win.Content(), func(c widget.Component) {
			if ta, ok := c.(*widgets.TextArea); ok && ta.Mono && strings.Contains(ta.Text, "MIME-Version:") {
				body = ta
			}
		})
		if body != nil {
			srcWin = win
			break
		}
	}
	if srcWin == nil {
		t.Fatal("source window not opened")
	}
	var body *widgets.TextArea
	widget.Walk(srcWin.Content(), func(c widget.Component) {
		if ta, ok := c.(*widgets.TextArea); ok && ta.Mono {
			body = ta
		}
	})
	if body == nil || !body.ReadOnly || !strings.Contains(body.Text, "MIME-Version:") {
		t.Fatalf("source window body %q", textPreview(body))
	}
	srcWin.Close()
	w.Close()
}

func textPreview(ta *widgets.TextArea) string {
	if ta == nil {
		return "<nil>"
	}
	if len(ta.Text) > 200 {
		return ta.Text[:200]
	}
	return ta.Text
}

func TestMailFolderTreePutsOutboxLast(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	assertOutboxPinnedBottom(t, mailTree(w))
	w.Close()
}

func TestMailMenuHoverDoesNotRebuildTree(t *testing.T) {
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	folder, _ := mailSidebarTrees(mailTree(w))
	if folder == nil {
		t.Fatal("mail chrome")
	}
	roots := folder.Roots
	pop := openAppMenu(t, a, w)
	if len(pop.Items) < 3 {
		t.Fatal("app menu")
	}
	for i := 0; i < 3; i++ {
		r := pop.ItemBounds(i)
		o := widget.DeviceOrigin(pop)
		w.Inject(platform.Event{
			Kind: platform.EventMouseMove,
			Pos:  paint2d.Pt(o.X+(r.Min.X+r.Max.X)*0.5, o.Y+(r.Min.Y+r.Max.Y)*0.5),
		})
		a.PumpOnce()
	}
	if folder.Roots[0] != roots[0] {
		t.Fatal("menu hover rebuilt the folder tree")
	}
	w.Close()
}

func mailSidebarTrees(root widget.Component) (folder, outbox *widgets.TreeView) {
	widget.Walk(root, func(c widget.Component) {
		tv, ok := c.(*widgets.TreeView)
		if !ok {
			return
		}
		if treeHasOutboxRoot(tv) {
			if outbox == nil {
				outbox = tv
			}
			return
		}
		if folder == nil {
			folder = tv
		}
	})
	return folder, outbox
}

func treeHasOutboxRoot(tv *widgets.TreeView) bool {
	if tv == nil {
		return false
	}
	for _, n := range tv.Roots {
		if n == nil {
			continue
		}
		if id, ok := n.Data.(mailcore.FolderID); ok && id == mailcore.FolderOutbox {
			return true
		}
		if strings.HasPrefix(n.Label, "Outbox") {
			return true
		}
	}
	return false
}

func assertOutboxPinnedBottom(t *testing.T, root widget.Component) {
	t.Helper()
	folder, pin := mailSidebarTrees(root)
	if folder == nil || len(folder.Roots) == 0 {
		t.Fatal("folder tree")
	}
	if treeHasOutboxRoot(folder) {
		t.Fatal("Outbox should not sit in the folder tree next to Tags")
	}
	last := folder.Roots[len(folder.Roots)-1]
	if last == nil || last.Label != "Tags" {
		label := ""
		if last != nil {
			label = last.Label
		}
		t.Fatalf("folder tree last root %q, want Tags", label)
	}
	if pin == nil || !treeHasOutboxRoot(pin) {
		t.Fatal("Outbox pin missing")
	}
	if pin.Bounds().Dy() > 48 {
		t.Fatalf("Outbox pin too tall %v (should be one row at the bottom)", pin.Bounds().Dy())
	}
	fo := widget.DeviceOrigin(folder)
	po := widget.DeviceOrigin(pin)
	if po.Y+0.5 < fo.Y+folder.Bounds().Dy()-pin.Bounds().Dy()-8 {
		t.Fatalf("Outbox not at the bottom of the folder pane: folder=%v..%v pin=%v",
			fo.Y, fo.Y+folder.Bounds().Dy(), po.Y)
	}
}

func assertNoUnreadFolderFooter(t *testing.T, root widget.Component) {
	t.Helper()
	walkAll(root, func(c widget.Component) {
		switch v := c.(type) {
		case *widgets.StatusBar:
			t.Fatal("status bar should stay gone")
		case *widgets.Label:
			if strings.Contains(strings.ToLower(v.Text), "unread in all folders") ||
				strings.Contains(strings.ToLower(v.Text), "unread folders") {
				t.Fatalf("unread-count footer still present: %q", v.Text)
			}
		}
	})
}

func TestMailAppMenu(t *testing.T) {
	isolateConfig(t)
	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(MailApp(a, w))
	a.PumpOnce()
	// One app menu, behind one button: no menu bar of File, Edit, View…
	walkAll(mailTree(w), func(c widget.Component) {
		if _, ok := c.(*widgets.MenuBar); ok {
			t.Fatal("a menu bar: the app menu is a button")
		}
	})
	items := appMenuRows(t, a, w)
	var labels []string
	var quit, prefs, view, notify, threaded, muted bool
	gone := []string{
		"Mail Toolbar", "Quick Filter Bar",
		"Sort by When", "Sort by Topic", "Sort by Who",
		"Dark", "Light", "Message Source",
	}
	topGone := []string{"Threaded", "Hide muted threads"}
	for _, it := range items {
		if it == nil {
			continue
		}
		label, _, _ := widgets.ParseMnemonic(it.Text)
		labels = append(labels, label)
		for _, g := range gone {
			if label == g {
				t.Fatalf("removed item still on M: %q %v", label, labels)
			}
		}
		for _, g := range topGone {
			if label == g {
				t.Fatalf("%q should live under View, not on M: %v", label, labels)
			}
		}
		switch label {
		case "Quit":
			quit = it.Shortcut == "Ctrl+Q" && it.OnClick != nil
		case "Settings":
			prefs = it.OnClick != nil
		case "Notify":
			notify = it.HasSubmenu()
			wantNotify := []string{"Notify on new mail", "VIP senders only", "Desktop notifications"}
			gotNotify := menuItemLabels(it.Submenu)
			for _, name := range wantNotify {
				if !containsLabel(gotNotify, name) {
					t.Fatalf("Notify submenu missing %q: %v", name, gotNotify)
				}
			}
			for _, sub := range it.Submenu {
				if sub == nil {
					continue
				}
				if !sub.Checkable {
					t.Fatalf("Notify item %q should be a check", sub.Text)
				}
			}
		case "View":
			view = it.HasSubmenu()
			want := []string{
				"Vertical (3-pane)", "Classic (preview below)",
				"Table view", "Card view",
				"Compact", "Default density", "Relaxed",
				"Threaded", "Hide muted threads",
			}
			got := menuItemLabels(it.Submenu)
			for _, name := range want {
				if !containsLabel(got, name) {
					t.Fatalf("View submenu missing %q: %v", name, got)
				}
			}
			for _, name := range gone {
				if containsLabel(got, name) {
					t.Fatalf("removed item under View: %q %v", name, got)
				}
			}
			for _, sub := range it.Submenu {
				if sub == nil {
					continue
				}
				subLabel, _, _ := widgets.ParseMnemonic(sub.Text)
				switch subLabel {
				case "Threaded":
					threaded = sub.Checkable
				case "Hide muted threads":
					muted = sub.Checkable
				}
			}
		}
	}
	if !view || !notify || !threaded || !muted || !prefs || !quit {
		t.Fatalf("M items view=%v notify=%v threaded=%v muted=%v prefs=%v quit=%v %v", view, notify, threaded, muted, prefs, quit, labels)
	}
	pos := map[string]int{}
	for i, l := range labels {
		if _, ok := pos[l]; !ok {
			pos[l] = i
		}
	}
	if pos["View"] > pos["Notify"] || pos["Notify"] > pos["Settings"] || pos["Settings"] > pos["Quit"] {
		t.Fatalf("order %v want View, Notify, Settings, Quit", labels)
	}
	w.Close()
}

func menuItemLabels(items []*widgets.MenuItem) []string {
	var out []string
	for _, it := range items {
		if it == nil || it.Separator {
			continue
		}
		label, _, _ := widgets.ParseMnemonic(it.Text)
		out = append(out, label)
	}
	return out
}

func containsLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}

func TestMailSettingsTabs(t *testing.T) {
	sock, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := OpenPrefs(a, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.PumpOnce()
	var bar *widgets.TabBar
	widget.Walk(mailTree(w), func(c widget.Component) {
		if tv, ok := c.(*widgets.TabBar); ok && bar == nil {
			bar = tv
		}
	})
	if bar == nil {
		t.Fatal("Settings tabs")
	}
	got := append([]string(nil), bar.Titles...)
	// Filters came back when importing other clients' filters needed a
	// place to see and manage them; Appearance when comms-mail got a theme
	// of its own, over the one every desktop-ui app shares; Keys with
	// signing and encrypting through secretvault.
	if strings.Join(got, ",") != "Accounts,Signatures,Tags,Filters,Security,Appearance" {
		t.Fatalf("Settings tabs %v want Accounts, Signatures, Tags, Filters, Security, Appearance", got)
	}
	for _, name := range []string{"Notify", "VIP", "Identities"} {
		if containsLabel(got, name) {
			t.Fatalf("removed Settings tab still present: %q %v", name, got)
		}
	}
	var add, edit, remove *widgets.Button
	walkAll(mailTree(w), func(c widget.Component) {
		b, ok := c.(*widgets.Button)
		if !ok {
			return
		}
		switch b.Text {
		case "Add":
			add = b
		case "Edit":
			edit = b
		case "Remove":
			remove = b
		}
	})
	if add == nil || edit == nil || remove == nil {
		t.Fatalf("Tags CRUD buttons add=%v edit=%v remove=%v", add, edit, remove)
	}
	prefs, err := cli.Tags()
	if err != nil {
		t.Fatal(err)
	}
	want := mailcore.TagNames(mailcore.DefaultTags())
	gotNames := mailcore.TagNames(prefs)
	if len(gotNames) != len(want) {
		t.Fatalf("prefs tags %v want %v", gotNames, want)
	}
	for i, name := range want {
		if !strings.EqualFold(gotNames[i], name) {
			t.Fatalf("prefs tags %v want %v", gotNames, want)
		}
	}
	if remove.Enabled() {
		t.Fatal("Remove should be disabled on the locked Unread tag")
	}
	w.Close()
}

func TestMailNotifyMenuPersists(t *testing.T) {
	sock, stop, err := mailcore.StartDemo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	cli, err := mailcore.DialWait(sock, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	a := ui.New(ui.Options{Look: style.DarkLook(), Headless: true})
	w, err := a.NewWindow(platform.WindowOptions{
		Title: "Mail", Width: 1280, Height: 800, Headless: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	w.SetContent(Open(a, w, cli, AppOptions{}))
	a.PumpOnce()

	before, err := cli.NotifyPrefs()
	if err != nil {
		t.Fatal(err)
	}
	var notifyOn, vipOnly *widgets.MenuItem
	for _, it := range appMenuRows(t, a, w) {
		if it == nil {
			continue
		}
		if label, _, _ := widgets.ParseMnemonic(it.Text); label != "Notify" {
			continue
		}
		for _, sub := range it.Submenu {
			if sub == nil {
				continue
			}
			subLabel, _, _ := widgets.ParseMnemonic(sub.Text)
			switch subLabel {
			case "Notify on new mail":
				notifyOn = sub
			case "VIP senders only":
				vipOnly = sub
			}
		}
	}
	if notifyOn == nil || notifyOn.OnClick == nil || vipOnly == nil || vipOnly.OnClick == nil {
		t.Fatal("M → Notify checks")
	}
	if notifyOn.Checked != before.Enabled || vipOnly.Checked != before.VIPOnly {
		t.Fatalf("notify checks enabled=%v vip=%v prefs %+v", notifyOn.Checked, vipOnly.Checked, before)
	}
	notifyOn.OnClick()
	vipOnly.OnClick()
	a.PumpOnce()
	after, err := cli.NotifyPrefs()
	if err != nil {
		t.Fatal(err)
	}
	if after.Enabled == before.Enabled || after.VIPOnly == before.VIPOnly {
		t.Fatalf("notify prefs unchanged: before %+v after %+v", before, after)
	}
	w.Close()
}

func cellInk(img *paint2d.Image, x0, x1 int) int {
	n := 0
	for y := 0; y < img.Height; y++ {
		for x := x0; x < x1 && x < img.Width; x++ {
			_, _, _, a := img.PremulAt(x, y)
			if a > 20 {
				n++
			}
		}
	}
	return n
}
