package config

import "testing"

func TestNormalizeKey(t *testing.T) {
	cases := map[string]string{
		"  sk-abc123  ":                "sk-abc123",
		"Bearer sk-abc123":             "sk-abc123",
		"bearer  sk-abc123":            "sk-abc123",
		"API_KEY=sk-abcdefgh":          "sk-abcdefgh",
		"export API_KEY=sk-abcdefgh":   "sk-abcdefgh",
		`export API_KEY="sk-abcdefgh"`: "sk-abcdefgh",
		"\"sk-abc123\"":                "sk-abc123",
		"sk-abc=def":                   "sk-abc=def", // 等号左边不是环境变量名，不能截断
		"abc123==/xyz789012345":        "abc123==/xyz789012345",
	}
	for in, want := range cases {
		if got := NormalizeKey(in); got != want {
			t.Errorf("NormalizeKey(%q)=%q，期望 %q", in, got, want)
		}
	}
}
