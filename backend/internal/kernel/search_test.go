package kernel

import "testing"

func TestEnglishTextIsLoweredAndStripped(t *testing.T) {
	got := NormaliseForSearch("Modular Monoliths, in Go!")
	want := "modular monoliths in go"

	if got != want {
		t.Errorf("NormaliseForSearch = %q, want %q", got, want)
	}
}

func TestPartsAreJoined(t *testing.T) {
	got := NormaliseForSearch("Title", "Summary", "Body")
	if got != "title summary body" {
		t.Errorf("NormaliseForSearch = %q", got)
	}
}

func TestArabicAndPersianLetterFormsCollapse(t *testing.T) {
	arabic := NormaliseForSearch("كتابي")
	persian := NormaliseForSearch("کتابی")

	if arabic != persian {
		t.Errorf("Arabic %q and Persian %q did not fold to the same text", arabic, persian)
	}
}

func TestZeroWidthNonJoinerIsRemoved(t *testing.T) {
	joined := NormaliseForSearch("نمونه‌کار")
	plain := NormaliseForSearch("نمونهکار")

	if joined != plain {
		t.Errorf("%q and %q differ; the zero-width non-joiner was not removed", joined, plain)
	}
}

func TestDiacriticsAndTatweelAreRemoved(t *testing.T) {
	decorated := NormaliseForSearch("مُحَمَّدـــ")
	plain := NormaliseForSearch("محمد")

	if decorated != plain {
		t.Errorf("%q and %q differ; diacritics or tatweel survived", decorated, plain)
	}
}

func TestPersianAndArabicDigitsFoldToAscii(t *testing.T) {
	cases := map[string]string{
		"نسخه ۲": "نسخه 2",
		"نسخه ٢": "نسخه 2",
		"نسخه 2": "نسخه 2",
	}

	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			if got := NormaliseForSearch(input); got != want {
				t.Errorf("NormaliseForSearch(%q) = %q, want %q", input, got, want)
			}
		})
	}
}

func TestAlefFormsCollapse(t *testing.T) {
	forms := []string{"أحمد", "إحمد", "آحمد", "احمد"}

	first := NormaliseForSearch(forms[0])
	for _, form := range forms[1:] {
		if got := NormaliseForSearch(form); got != first {
			t.Errorf("NormaliseForSearch(%q) = %q, want %q", form, got, first)
		}
	}
}

func TestPunctuationBecomesSeparators(t *testing.T) {
	got := NormaliseForSearch("go/rust;c++")
	want := "go rust c"

	if got != want {
		t.Errorf("NormaliseForSearch = %q, want %q", got, want)
	}
}

func TestWhitespaceIsCollapsed(t *testing.T) {
	got := NormaliseForSearch("  many    spaces\n\tand tabs  ")
	want := "many spaces and tabs"

	if got != want {
		t.Errorf("NormaliseForSearch = %q, want %q", got, want)
	}
}

func TestEmptyInputStaysEmpty(t *testing.T) {
	if got := NormaliseForSearch("", "   ", "\n"); got != "" {
		t.Errorf("NormaliseForSearch = %q, want an empty string", got)
	}
}
