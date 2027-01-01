package kernel

import "testing"

func TestAsciiSlugsAreAccepted(t *testing.T) {
	cases := map[string]string{
		"simple":          "portfolio",
		"hyphenated":      "portfolio-platform",
		"with digits":     "go-1-27",
		"uppercase input": "Portfolio-Platform",
		"padded":          "  portfolio-platform  ",
		"edge hyphens":    "-portfolio-",
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			slug, err := NewSlug(raw)
			if err != nil {
				t.Fatalf("NewSlug(%q) failed: %v", raw, err)
			}
			if slug.String() != "portfolio" && slug.String() != "portfolio-platform" && slug.String() != "go-1-27" {
				t.Errorf("NewSlug(%q) = %q", raw, slug.String())
			}
		})
	}
}

func TestPersianSlugsAreAccepted(t *testing.T) {
	slug, err := NewSlug("سکوی-نمونه‌کار")
	if err != nil {
		t.Fatalf("NewSlug rejected a Persian slug: %v", err)
	}
	if slug.String() != "سکوی-نمونه‌کار" {
		t.Errorf("slug = %q, want the Persian text unchanged", slug.String())
	}
}

func TestArabicLetterFormsAreUnified(t *testing.T) {
	arabic, err := NewSlug("كتابي")
	if err != nil {
		t.Fatalf("NewSlug failed: %v", err)
	}
	persian, err := NewSlug("کتابی")
	if err != nil {
		t.Fatalf("NewSlug failed: %v", err)
	}

	if arabic.String() != persian.String() {
		t.Errorf("Arabic kaf/yeh were not folded to their Persian forms: %q vs %q",
			arabic.String(), persian.String())
	}
}

func TestPersianDigitsAreFolded(t *testing.T) {
	slug, err := NewSlug("نسخه-۲")
	if err != nil {
		t.Fatalf("NewSlug failed: %v", err)
	}
	if slug.String() != "نسخه-2" {
		t.Errorf("slug = %q, want the Persian digit folded to ASCII", slug.String())
	}
}

func TestSlugsRejectUnsafeCharacters(t *testing.T) {
	cases := map[string]string{
		"space":           "portfolio platform",
		"slash":           "portfolio/platform",
		"question mark":   "portfolio?x",
		"hash":            "portfolio#x",
		"percent":         "portfolio%20x",
		"dot":             "portfolio.platform",
		"double hyphen":   "portfolio--platform",
		"empty":           "",
		"only hyphens":    "---",
		"leading zwnj":    "‌portfolio",
		"zwnj after dash": "portfolio-‌platform",
	}

	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewSlug(raw); err == nil {
				t.Errorf("NewSlug(%q) was accepted", raw)
			}
		})
	}
}

func TestSlugLengthIsBounded(t *testing.T) {
	long := make([]rune, MaxSlugLength+1)
	for i := range long {
		long[i] = 'a'
	}

	if _, err := NewSlug(string(long)); err == nil {
		t.Error("NewSlug accepted a slug longer than the maximum")
	}
}
