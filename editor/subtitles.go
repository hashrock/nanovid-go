package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashrock/nanovid-go/model"
)

// Cue は字幕 1 枚。時刻は書き出した動画の頭を 0 とした秒。
type Cue struct {
	Start, End float64
	Text       string
}

// Cues はタイムラインのテキストクリップを字幕にする（Swift 版の SubtitleExport と同じ）。
// 隠したトラックと書き出す範囲の外は出さない。範囲の端にかかるものは端で切る。
// 文言は、テンプレートの文字列の props を定義の順に改行でつないだもの。
func Cues(p *model.Project) []Cue {
	from, to := p.OutputStart(), p.OutputEnd()
	var cues []Cue
	for _, t := range p.Tracks {
		if t.IsHidden {
			continue
		}
		for _, c := range t.Clips {
			if c.Content.Text == nil {
				continue
			}
			tmpl := p.Template(c.Content.Text.TemplateID)
			if tmpl == nil {
				continue
			}
			start, end := max(c.Start, from), min(c.End(), to)
			if end-start <= 1e-9 {
				continue
			}
			text := CueText(*c.Content.Text, *tmpl)
			if text == "" {
				continue
			}
			cues = append(cues, Cue{start - from, end - from, text})
		}
	}
	slices.SortStableFunc(cues, func(a, b Cue) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
	return cues
}

// CueText はクリップの文言。
func CueText(i model.TextInstance, t model.TextTemplate) string {
	var lines []string
	for _, d := range t.Props {
		if d.Type != model.PropString {
			continue
		}
		v, ok := i.Value(d.Key, t)
		if !ok {
			continue
		}
		if s := normalizeCue(v.String); s != "" {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, "\n")
}

func normalizeCue(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func cueMillis(c Cue) (int, int) {
	start := max(0, int(c.Start*1000+0.5))
	return start, max(start+1, int(c.End*1000+0.5))
}

func timestamp(ms int, sep string) string {
	s := ms / 1000
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", s/3600, s/60%60, s%60, sep, ms%1000)
}

// SRT は SubRip。
func SRT(cues []Cue) string {
	var parts []string
	for i, c := range cues {
		a, b := cueMillis(c)
		parts = append(parts, fmt.Sprintf("%d\n%s --> %s\n%s\n", i+1, timestamp(a, ","), timestamp(b, ","), c.Text))
	}
	return strings.Join(parts, "\n")
}

// VTT は WebVTT。文言の & < > は実体参照にする。
func VTT(cues []Cue) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	var parts []string
	for _, c := range cues {
		a, b := cueMillis(c)
		parts = append(parts, fmt.Sprintf("%s --> %s\n%s\n", timestamp(a, "."), timestamp(b, "."), esc.Replace(c.Text)))
	}
	if len(parts) == 0 {
		return "WEBVTT\n"
	}
	return "WEBVTT\n\n" + strings.Join(parts, "\n")
}
