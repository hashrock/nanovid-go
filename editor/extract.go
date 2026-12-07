package editor

import (
	"slices"

	"github.com/hashrock/nanovid-go/model"
)

// MARK: - 切り抜き（範囲を抜いて詰める）

// MarkExtractStart は再生ヘッドの位置を切り抜きの開始にする。
func (s *Store) MarkExtractStart() {
	t := s.Project.Canvas.Snap(s.Playhead)
	s.ExtractStart = &t
	s.changed()
}

// CancelExtract は切り抜きの印を外す。
func (s *Store) CancelExtract() {
	s.ExtractStart = nil
	s.changed()
}

// PendingExtract は印から再生ヘッドまでの範囲。打っていなければ ok が false。
func (s *Store) PendingExtract() (r model.Range, ok bool) {
	if s.ExtractStart == nil {
		return r, false
	}
	a, b := *s.ExtractStart, s.Project.Canvas.Snap(s.Playhead)
	return model.Range{Start: min(a, b), End: max(a, b)}, true
}

// ExtractMarked は印から再生ヘッドまでを抜いて詰め、再生ヘッドを抜いた所へ置く。
func (s *Store) ExtractMarked() {
	r, ok := s.PendingExtract()
	s.ExtractStart = nil
	if !ok || r.End-r.Start < 1e-6 {
		s.changed()
		return
	}
	s.Extract([]model.Range{r})
	s.Playhead = r.Start
	s.changed()
}

// Extract はいくつもの範囲を全トラック（ロックしたものを除く）から抜き、後ろを詰める。
// 取り消しは 1 回で全部戻る。範囲は昇順で重ならないこと。後ろから抜くので手前の位置はずれない。
func (s *Store) Extract(ranges []model.Range) {
	ranges = slices.DeleteFunc(slices.Clone(ranges), func(r model.Range) bool { return r.End-r.Start <= 1e-6 })
	if len(ranges) == 0 {
		return
	}
	s.Edit(func(p *model.Project) {
		for ti := range p.Tracks {
			if p.Tracks[ti].IsLocked {
				continue
			}
			clips := p.Tracks[ti].Clips
			for k := len(ranges) - 1; k >= 0; k-- {
				var next []model.Clip
				for _, c := range clips {
					next = append(next, Cut(c, ranges[k])...)
				}
				clips = next
			}
			if clips == nil {
				clips = []model.Clip{}
			}
			p.Tracks[ti].Clips = clips
			sortClips(&p.Tracks[ti])
		}
	})
	s.Selected = map[string]bool{}
	s.changed()
}

// Cut はクリップ 1 本を範囲で切る。範囲にかかった部分だけ捨てて前後をつなぎ、
// 範囲より後ろは抜いたぶん前へ詰める。
func Cut(c model.Clip, r model.Range) []model.Clip {
	length := r.End - r.Start
	if c.End() <= r.Start+eps {
		return []model.Clip{c}
	}
	if c.Start >= r.End-eps {
		c.Start -= length
		return []model.Clip{c}
	}
	var out []model.Clip
	if c.Start < r.Start-eps {
		head := c
		head.Duration = r.Start - c.Start
		head.Fade.Out = 0
		head.Fade = head.Fade.Clamped(head.Duration)
		out = append(out, head)
	}
	if c.End() > r.End+eps {
		tail := c
		tail.Content = c.Content.Clone()
		tail.ID = model.NewID()
		tail.Start = r.Start
		tail.Duration = c.End() - r.End
		tail.Fade.In = 0
		tail.Fade = tail.Fade.Clamped(tail.Duration)
		if tail.Content.Media != nil {
			tail.Content.Media.SourceStart += r.End - c.Start
		}
		out = append(out, tail)
	}
	return out
}
