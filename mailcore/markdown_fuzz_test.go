package mailcore

import "testing"

// FuzzHTMLToMarkdown converts HTML mail to Markdown: the walk over the
// parsed document (codecs-text-html's, fuzzed there), lists, tables,
// links and images, and the escaping of Markdown's own characters.
func FuzzHTMLToMarkdown(f *testing.F) {
	for _, s := range []string{
		`<html><body><h1>Title</h1><p>Some <b>bold</b>, <i>it</i>, <a href="https://example.com/?a=1&b=[2]">a [link]</a> and <img src="cid:x" alt="pic*">.</p><ul><li>one<ol><li>nested</li></ol></li><li>two</li></ul><blockquote><p>quoted<br>line</p></blockquote><pre>  code *x*</pre></body></html>`,
		`<table><tr><th>a|b</th><th>c</th></tr><tr><td colspan=2>d</td></tr><tr><td><table><tr><td>in</td></tr></table></td></tr></table>`,
		`<p>1. not a list</p><p># not a heading</p><p>\* _x_ ` + "`y`" + `</p><hr><div><div><div>deep</div></div></div>`,
		`<noscript>shown?</noscript><script>no</script><a href="javascript:x">j</a>`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		_ = HTMLToMarkdown(src)
	})
}
