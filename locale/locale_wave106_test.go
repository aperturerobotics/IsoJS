package locale

import "testing"

func BenchmarkLocaleParseCommon(b *testing.B) {
	tags := []string{"en", "en-US", "zh-Hans-CN", "fr-CA"}
	b.ReportAllocs()
	for b.Loop() {
		for _, raw := range tags {
			tag, err := Parse(raw)
			if err != nil || tag.Language == "" {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkLocaleTagString(b *testing.B) {
	t1 := Tag{Language: "en"}
	t2 := Tag{Language: "zh", Script: "Hans", Region: "CN"}
	b.ReportAllocs()
	for b.Loop() {
		if len(t1.String()) == 0 || len(t2.String()) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkLocaleCompareStringsASCII(b *testing.B) {
	tag := Tag{Language: "en", Region: "US"}
	b.ReportAllocs()
	for b.Loop() {
		if CompareStrings("HelloWorld123", "helloworld123", tag) == 0 {
			b.Fatal("expected tiebreak")
		}
		if CompareStrings("alpha", "beta", tag) >= 0 {
			b.Fatal("expected < 0")
		}
	}
}

func TestLocaleWave106(t *testing.T) {
	tag, err := Parse("zh-hans-cn-1996-1901")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := tag.String(), "zh-Hans-CN-1901-1996"; got != want {
		t.Fatalf("tag = %q, want %q", got, want)
	}
	if _, err := Parse("en-1996-1996"); err == nil {
		t.Fatal("expected duplicate variant error")
	}
	if CompareStrings("Abc", "abc", tag) >= 0 {
		t.Fatal("expected uppercase before lowercase tiebreak")
	}
	if CompareStrings("caf\u00c9", "caf\u00e9", tag) >= 0 {
		t.Fatal("expected non-ascii tiebreak")
	}
}
