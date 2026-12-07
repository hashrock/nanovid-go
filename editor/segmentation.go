package editor

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashrock/nanovid-go/model"
)

// TranscribedWord は書き起こしの最小単位。認識器が返す語（日本語なら文節に近い）とその時刻（秒）。
type TranscribedWord struct {
	// Text は認識器が返したままの文字列。前後の空白も含む（英語の語間を保つため）。
	Text       string
	Start, End float64
}

// SubtitleLine は 1 枚ぶんの字幕。
type SubtitleLine struct {
	Text            string
	Start, Duration float64
}

func (l SubtitleLine) End() float64 { return l.Start + l.Duration }

// SegmentOptions は書き起こしを字幕の枚数に割るときの目安。
type SegmentOptions struct {
	PauseThreshold float64 // これ以上の無音があれば区切る
	MaxCharacters  int     // 1 枚に入れる文字数の上限。超えたら割る
	MinDuration    float64 // 短すぎると読めないので、最低これだけは出す
	MaxDuration    float64 // 長く出しっぱなしにしない
}

// DefaultSegmentOptions は Swift 版と同じ既定。
var DefaultSegmentOptions = SegmentOptions{PauseThreshold: 0.4, MaxCharacters: 20, MinDuration: 0.6, MaxDuration: 6}

// SubtitleLines は書き起こしを字幕の枚数に割る（Swift 版の SubtitleSegmentation）。
//
// 話の切れ目（無音・文の終わり）で区切るのが基本。それでも長いものは、読点を優先して
// 文字数で均等に割る。一文まるごとだと画面に入りきらず、秒数で機械的に割ると文の途中で切れるため。
func SubtitleLines(words []TranscribedWord, o SegmentOptions) []SubtitleLine {
	var usable []TranscribedWord
	for _, w := range words {
		if strings.TrimSpace(w.Text) != "" {
			usable = append(usable, w)
		}
	}
	slices.SortStableFunc(usable, func(a, b TranscribedWord) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
	if len(usable) == 0 {
		return nil
	}
	var lines []SubtitleLine
	for _, group := range chunkWords(usable, o) {
		for _, part := range splitWords(group, o) {
			if l, ok := makeLine(part); ok {
				lines = append(lines, l)
			}
		}
	}
	return stretchShortLines(lines, o)
}

// chunkWords は文末・間・出しっぱなしの上限で、意味のまとまりに切る。
func chunkWords(words []TranscribedWord, o SegmentOptions) [][]TranscribedWord {
	var out [][]TranscribedWord
	var group []TranscribedWord
	for _, w := range words {
		if n := len(group); n > 0 {
			prev, first := group[n-1], group[0]
			if endsWith(prev, sentenceEnders) || w.Start-prev.End >= o.PauseThreshold || w.End-first.Start > o.MaxDuration {
				out = append(out, group)
				group = nil
			}
		}
		group = append(group, w)
	}
	if len(group) > 0 {
		out = append(out, group)
	}
	return out
}

// splitWords は長すぎるまとまりを、読点を優先しつつ均等に割る。
// 端数が出ないよう、まず何枚に割るかを決めてから目標の文字数を出す。
func splitWords(words []TranscribedWord, o SegmentOptions) [][]TranscribedWord {
	total := utf8.RuneCountInString(trimmedText(words))
	if total <= o.MaxCharacters || len(words) <= 1 {
		return [][]TranscribedWord{words}
	}
	parts := max(2, int(math.Ceil(float64(total)/float64(o.MaxCharacters))))
	target := int(math.Ceil(float64(total) / float64(parts)))
	soft := max(1, int(float64(target)*0.6))

	var out [][]TranscribedWord
	var group []TranscribedWord
	for i, w := range words {
		group = append(group, w)
		if i == len(words)-1 {
			continue
		}
		n := utf8.RuneCountInString(trimmedText(group))
		if endsWith(w, clauseBreaks) && n >= soft || n >= target {
			out = append(out, group)
			group = nil
		}
	}
	if len(group) > 0 {
		out = append(out, group)
	}
	return out
}

const (
	sentenceEnders = "。．！？.!?"
	clauseBreaks   = "、，,"
)

func endsWith(w TranscribedWord, set string) bool {
	t := strings.TrimRight(strings.TrimLeft(w.Text, " \t"), " \t")
	if t == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(t)
	return strings.ContainsRune(set, r)
}

func trimmedText(words []TranscribedWord) string {
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w.Text)
	}
	return strings.TrimSpace(b.String())
}

func makeLine(words []TranscribedWord) (SubtitleLine, bool) {
	if len(words) == 0 {
		return SubtitleLine{}, false
	}
	text := trimmedText(words)
	if text == "" {
		return SubtitleLine{}, false
	}
	return SubtitleLine{Text: text, Start: words[0].Start, Duration: max(words[len(words)-1].End-words[0].Start, 0)}, true
}

// stretchShortLines は短すぎる字幕を読める長さまで伸ばす。次の字幕にはぶつけない。
func stretchShortLines(lines []SubtitleLine, o SegmentOptions) []SubtitleLine {
	for i := range lines {
		if lines[i].Duration >= o.MinDuration {
			continue
		}
		limit := math.MaxFloat64
		if i+1 < len(lines) {
			limit = lines[i+1].Start - lines[i].Start
		}
		lines[i].Duration = min(max(lines[i].Duration, o.MinDuration), max(limit, 0))
	}
	return lines
}

// ApplySubtitles は字幕を新しいトラック「字幕（自動）」に、テンプレートの最初の文字の項目で並べる。
// 既存のテロップは壊さず、気に入らなければトラックごと消せる。置いたクリップを選ぶ。
func (s *Store) ApplySubtitles(lines []SubtitleLine, templateID string) error {
	t := s.Project.Template(templateID)
	if t == nil {
		return fmt.Errorf("テンプレートが見つかりません")
	}
	key := ""
	for _, d := range t.Props {
		if d.Type == model.PropString {
			key = d.Key
			break
		}
	}
	if key == "" {
		return fmt.Errorf("テンプレートに文字を入れる項目がありません")
	}
	if len(lines) == 0 {
		return fmt.Errorf("音声から文字を聞き取れませんでした")
	}
	made := map[string]bool{}
	s.Edit(func(p *model.Project) {
		c := p.Canvas
		tr := model.Track{ID: model.NewID(), Name: UniqueTrackName("字幕（自動）", p), Kind: model.TrackVideo}
		for _, l := range lines {
			clip := model.Clip{
				ID:       model.NewID(),
				Start:    c.Snap(l.Start),
				Duration: max(c.FrameDuration(), c.Snap(l.Duration)),
				Content: model.ClipContent{Text: &model.TextInstance{
					TemplateID: templateID,
					Props:      map[string]model.PropValue{key: model.StringValue(l.Text)},
				}},
			}
			clip = model.NewClipDefaults(clip)
			made[clip.ID] = true
			tr.Clips = append(tr.Clips, clip)
		}
		p.Tracks = append(p.Tracks, tr) // 配列の末尾が最前面
	})
	s.Selected = made
	s.Notify()
	return nil
}

// UniqueTrackName は同じ名前のトラックが並ばないよう、base に番号を付ける。
func UniqueTrackName(base string, p *model.Project) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(p.Tracks, func(t model.Track) bool { return t.Name == n })
	}
	if !taken(base) {
		return base
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s %d", base, i); !taken(n) {
			return n
		}
	}
}
