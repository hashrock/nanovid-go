package editor

import (
	"math"
	"testing"
	"unicode/utf8"

	"github.com/hashrock/nanovid-go/model"
)

// Swift 版の SubtitleSegmentationTests と同じ場合。

func w(text string, start, end float64) TranscribedWord {
	return TranscribedWord{Text: text, Start: start, End: end}
}

func TestSegmentation(t *testing.T) {
	d := DefaultSegmentOptions
	t.Run("無音で区切る", func(t *testing.T) {
		l := SubtitleLines([]TranscribedWord{w("今回は", 0, 0.6), w("nanovid の話", 0.6, 1.4), w("まずは", 2.2, 2.8), w("タイムライン", 2.8, 3.4)}, d)
		if len(l) != 2 || l[0].Text != "今回はnanovid の話" || l[1].Text != "まずはタイムライン" || math.Abs(l[1].Start-2.2) > 1e-9 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("無音が閾値に満たなければ続ける", func(t *testing.T) {
		l := SubtitleLines([]TranscribedWord{w("あいう", 0, 0.5), w("えお", 0.7, 1.2)}, d)
		if len(l) != 1 || l[0].Text != "あいうえお" {
			t.Errorf("%+v", l)
		}
	})
	t.Run("文字数の上限を超えたら割る", func(t *testing.T) {
		o := d
		o.MaxCharacters = 6
		var ws []TranscribedWord
		for i := range 5 {
			ws = append(ws, w("あいう", float64(i)*0.3, float64(i)*0.3+0.3))
		}
		l := SubtitleLines(ws, o)
		for _, x := range l {
			if utf8.RuneCountInString(x.Text) > 6 {
				t.Errorf("長すぎる: %q", x.Text)
			}
		}
		if len(l) != 3 {
			t.Errorf("15 文字 ÷ 6 文字: %+v", l)
		}
	})
	t.Run("長く出しっぱなしにしない", func(t *testing.T) {
		o := d
		o.MaxDuration, o.MaxCharacters = 2, 999
		var ws []TranscribedWord
		for i := range 6 {
			ws = append(ws, w("あ", float64(i), float64(i)+0.9))
		}
		l := SubtitleLines(ws, o)
		for _, x := range l {
			if x.Duration > o.MaxDuration+1e-9 {
				t.Errorf("長く出す: %+v", x)
			}
		}
		if len(l) < 2 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("文の終わりで区切る", func(t *testing.T) {
		l := SubtitleLines([]TranscribedWord{w("これは一文目です。", 0, 1), w("これが二文目", 1.05, 1.9)}, d)
		if len(l) != 2 || l[0].Text != "これは一文目です。" || l[1].Text != "これが二文目" {
			t.Errorf("%+v", l)
		}
	})
	t.Run("長い文は均等に割る", func(t *testing.T) {
		var ws []TranscribedWord
		for i := range 12 {
			ws = append(ws, w("あい", float64(i)*0.2, float64(i)*0.2+0.2))
		}
		l := SubtitleLines(ws, d)
		if len(l) != 2 {
			t.Fatalf("%+v", l)
		}
		a, b := utf8.RuneCountInString(l[0].Text), utf8.RuneCountInString(l[1].Text)
		if a > 20 || b > 20 || a-b > 2 || b-a > 2 {
			t.Errorf("偏る: %d %d", a, b)
		}
	})
	t.Run("割るときは読点を優先する", func(t *testing.T) {
		o := d
		o.MaxCharacters = 12
		l := SubtitleLines([]TranscribedWord{w("まずはこれ、", 0, 0.8), w("つぎにこれ", 0.85, 1.6), w("をやります", 1.65, 2.4)}, o)
		if len(l) == 0 || l[0].Text != "まずはこれ、" {
			t.Errorf("%+v", l)
		}
	})
	t.Run("短すぎる字幕は読める長さまで伸ばす", func(t *testing.T) {
		l := SubtitleLines([]TranscribedWord{w("はい", 0, 0.2)}, d)
		if len(l) != 1 || math.Abs(l[0].Duration-0.6) > 1e-9 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("伸ばしても次の字幕にはぶつけない", func(t *testing.T) {
		l := SubtitleLines([]TranscribedWord{w("はい", 0, 0.1), w("つぎ", 0.5, 1.2)}, d)
		if len(l) != 2 || math.Abs(l[0].Duration-0.5) > 1e-9 || l[0].End() > l[1].Start+1e-9 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("空白だけの語は捨て、前後の空白は落とし、英語の語間は保つ", func(t *testing.T) {
		if l := SubtitleLines([]TranscribedWord{w("  ", 0, 0.1), w("ほんぶん", 0.1, 0.8)}, d); len(l) != 1 || l[0].Text != "ほんぶん" {
			t.Errorf("%+v", l)
		}
		if l := SubtitleLines([]TranscribedWord{w("Hello", 0, 0.4), w(" world", 0.4, 0.9)}, d); l[0].Text != "Hello world" {
			t.Errorf("%+v", l)
		}
		if l := SubtitleLines([]TranscribedWord{w(" こんにちは ", 0, 0.8)}, d); l[0].Text != "こんにちは" {
			t.Errorf("%+v", l)
		}
	})
}

func TestApplySubtitles(t *testing.T) {
	s := New(model.Starter(), "", "")
	tmpl := s.Project.TextTemplates[0].ID
	n := len(s.Project.Tracks)
	lines := []SubtitleLine{{Text: "一", Start: 0.51, Duration: 1}, {Text: "二", Start: 2, Duration: 0.001}}
	if err := s.ApplySubtitles(lines, tmpl); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplySubtitles(lines, tmpl); err != nil {
		t.Fatal(err)
	}
	if len(s.Project.Tracks) != n+2 {
		t.Fatalf("トラック %d", len(s.Project.Tracks))
	}
	tr := s.Project.Tracks[n+1]
	if tr.Name != "字幕（自動） 2" || len(tr.Clips) != 2 || len(s.Selected) != 2 {
		t.Errorf("%s %d %d", tr.Name, len(tr.Clips), len(s.Selected))
	}
	c := tr.Clips[1]
	if c.Duration < s.Project.Canvas.FrameDuration()-1e-9 || c.Opacity != 1 {
		t.Errorf("短すぎる字幕は 1 コマに、既定値は入る: %+v", c)
	}
	if math.Abs(tr.Clips[0].Start-s.Project.Canvas.Snap(0.51)) > 1e-9 {
		t.Errorf("コマに寄せる: %v", tr.Clips[0].Start)
	}
	s.Undo()
	if len(s.Project.Tracks) != n+1 {
		t.Errorf("1 回の取り消しで消える")
	}
}
