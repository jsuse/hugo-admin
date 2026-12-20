package httpapi

import "testing"

func TestSyncedPostPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"post/2026-12-20-my-slug/index.md", "post/zh-cn--my-slug.md"},
		{"post/2026-12-20-zh-cn-hello/index.md", "post/zh-cn--hello.md"},
		{"post/2026-12-20-en-hello/index.md", "post/en--hello.md"},
		{"post/zh-cn--already.md", ""},
		{"post/2026-12-20-foo/bar.md", ""},
		{"other/2026-12-20-foo/index.md", ""},
		{"post/2026-12-20-/index.md", ""},
	}
	for _, c := range cases {
		if got := syncedPostPath(c.in); got != c.want {
			t.Errorf("syncedPostPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}