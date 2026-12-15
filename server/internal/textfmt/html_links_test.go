package textfmt

import (
	"fmt"
	"strings"
	"testing"
)

func TestWithHTMLLinks(t *testing.T) {
	const ignored = `<a href="#top">top</a><a href=" MAILTO:test@example.com ">email</a>
		<a href="">empty</a><a href="javascript:alert(1)">script</a>
		<!-- <a href="/hidden">hidden</a> --><script>"<a href='/fake'>fake</a>"</script>`
	if got := WithHTMLLinks("body", ignored); got != "body" {
		t.Fatalf("unexpected links: %q", got)
	}
	got := WithHTMLLinks("body", ignored+`<A HREF='/reply'><img alt="立即回复"></A>
		<a href="/reply">duplicate</a><a href="/details">Job<br>details</a>`)
	if !strings.HasSuffix(got, "\n- 立即回复 (/reply)\n- Job details (/details)") || strings.Count(got, "/reply") != 1 {
		t.Fatalf("links: %q", got)
	}
}

func TestWithHTMLLinksLimit(t *testing.T) {
	var markup strings.Builder
	for i := 1; i <= maxHTMLLinks+2; i++ {
		fmt.Fprintf(&markup, `<a href="/%[1]d">job</a><a href="/%[1]d">duplicate</a>`, i)
	}
	got := WithHTMLLinks("body", markup.String())
	if strings.Count(got, "\n- ") != maxHTMLLinks || !strings.HasSuffix(got, fmt.Sprintf("job (/%d)\n(2 more links omitted)", maxHTMLLinks)) {
		t.Fatalf("limit or omitted count: %q", got)
	}
}
