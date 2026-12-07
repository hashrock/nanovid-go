package editor

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/hashrock/nanovid-go/model"
)

const eps = 1e-9

// MARK: - 素材とクリップの追加

// AddAssets は素材を登録する。同じパスの素材はもう一度登録しない。登録済みも含めて返す。
func (s *Store) AddAssets(assets []model.Asset) []model.Asset {
	var out, fresh []model.Asset
	for _, a := range assets {
		same := func(b model.Asset) bool { return b.Resolve(s.Base) == a.Resolve(s.Base) }
		if i := slices.IndexFunc(s.Project.Assets, same); i >= 0 {
			out = append(out, s.Project.Assets[i])
			continue
		}
		if i := slices.IndexFunc(fresh, same); i >= 0 {
			out = append(out, fresh[i])
			continue
		}
		out = append(out, a)
		fresh = append(fresh, a)
	}
	if len(fresh) > 0 {
		s.Edit(func(p *model.Project) { p.Assets = append(p.Assets, fresh...) })
	}
	return out
}

func trackKindFor(a *model.Asset) model.TrackKind {
	if a.Kind == model.AssetAudio {
		return model.TrackAudio
	}
	return model.TrackVideo
}

func (s *Store) mediaDuration(a *model.Asset) float64 {
	c := s.Project.Canvas
	if a.Kind == model.AssetImage {
		return 5
	}
	return c.Snap(max(a.Duration, c.FrameDuration()))
}

// AppendAtEnd は素材を、種類の合うトラックの末尾に並べる。置いたクリップの ID を返す。
func (s *Store) AppendAtEnd(assets []model.Asset) []string {
	var placed []string
	if len(assets) == 0 {
		return nil
	}
	s.Edit(func(p *model.Project) {
		for _, a := range assets {
			kind := trackKindFor(&a)
			ti := -1
			for i, t := range p.Tracks {
				if t.Kind == kind {
					ti = i
				}
			}
			if ti < 0 {
				continue
			}
			c := model.Clip{
				ID: model.NewID(), Name: a.DisplayName,
				Start:    p.Canvas.Snap(p.Tracks[ti].Duration()),
				Duration: s.mediaDuration(&a),
				Content:  model.ClipContent{Media: &model.MediaRef{AssetID: a.ID}},
			}
			c = model.NewClipDefaults(c)
			p.Tracks[ti].Clips = append(p.Tracks[ti].Clips, c)
			sortClips(&p.Tracks[ti])
			placed = append(placed, c.ID)
		}
	})
	return placed
}

// AddMediaClip は素材のクリップを trackID の at 秒に置く。
func (s *Store) AddMediaClip(assetID, trackID string, at float64) string {
	a := s.Project.Asset(assetID)
	ti := s.TrackIndex(trackID)
	if a == nil || ti < 0 {
		return ""
	}
	if !accepts(s.Project.Tracks[ti].Kind, a.Kind == model.AssetAudio) {
		s.Message = "映像と音声のトラックは取り違えられない"
		s.changed()
		return ""
	}
	c := model.NewClipDefaults(model.Clip{
		ID: model.NewID(), Name: a.DisplayName,
		Start: s.Project.Canvas.Snap(max(0, at)), Duration: s.mediaDuration(a),
		Content: model.ClipContent{Media: &model.MediaRef{AssetID: assetID}},
	})
	s.Edit(func(p *model.Project) {
		p.Tracks[ti].Clips = append(p.Tracks[ti].Clips, c)
		sortClips(&p.Tracks[ti])
	})
	s.Selected = map[string]bool{c.ID: true}
	s.changed()
	return c.ID
}

// AddTextClip はテンプレートのテキストクリップを置く。
func (s *Store) AddTextClip(templateID, trackID string, at, duration float64) string {
	t := s.Project.Template(templateID)
	ti := s.TrackIndex(trackID)
	if t == nil || ti < 0 || s.Project.Tracks[ti].Kind != model.TrackVideo {
		return ""
	}
	c := model.NewClipDefaults(model.Clip{
		ID: model.NewID(), Name: t.Name,
		Start: s.Project.Canvas.Snap(max(0, at)), Duration: s.Project.Canvas.Snap(duration),
		Content: model.ClipContent{Text: &model.TextInstance{TemplateID: templateID, Props: map[string]model.PropValue{}}},
	})
	s.Edit(func(p *model.Project) {
		p.Tracks[ti].Clips = append(p.Tracks[ti].Clips, c)
		sortClips(&p.Tracks[ti])
	})
	s.Selected = map[string]bool{c.ID: true}
	s.changed()
	return c.ID
}

// MARK: - 選択と削除

// Select はクリップを選ぶ。extend なら選択に足す・外す。
func (s *Store) Select(id string, extend bool) {
	if extend {
		if s.Selected[id] {
			delete(s.Selected, id)
		} else {
			s.Selected[id] = true
		}
	} else {
		s.Selected = map[string]bool{id: true}
	}
	if ti, _ := s.Locate(id); ti >= 0 {
		s.SelectedTrack = s.Project.Tracks[ti].ID
	}
	s.changed()
}

// ClearSelection は選択を外す。
func (s *Store) ClearSelection() {
	if len(s.Selected) == 0 {
		return
	}
	s.Selected = map[string]bool{}
	s.changed()
}

// SelectAll はすべてのクリップを選ぶ（ロックしたトラックは除く）。
func (s *Store) SelectAll() {
	s.Selected = map[string]bool{}
	for _, t := range s.Project.Tracks {
		if t.IsLocked {
			continue
		}
		for _, c := range t.Clips {
			s.Selected[c.ID] = true
		}
	}
	s.changed()
}

// SelectRange は時間とトラックの範囲で囲って選ぶ（矩形選択）。additive なら base に足す。
func (s *Store) SelectRange(from, to float64, trackIDs map[string]bool, additive bool, base map[string]bool) {
	hit := map[string]bool{}
	for _, t := range s.Project.Tracks {
		if !trackIDs[t.ID] || t.IsLocked {
			continue
		}
		for _, c := range t.Clips {
			if c.Start < to && c.End() > from || from == to && c.Contains(from) {
				hit[c.ID] = true
			}
		}
	}
	if additive {
		for id := range base {
			hit[id] = true
		}
	}
	s.Selected = hit
	s.changed()
}

func (s *Store) removeClips(p *model.Project, ids map[string]bool) {
	for i := range p.Tracks {
		p.Tracks[i].Clips = slices.DeleteFunc(p.Tracks[i].Clips, func(c model.Clip) bool { return ids[c.ID] })
	}
}

// DeleteSelection は選んだクリップを消す。
func (s *Store) DeleteSelection() {
	if len(s.Selected) == 0 {
		return
	}
	ids := s.Selected
	s.Edit(func(p *model.Project) { s.removeClips(p, ids) })
	s.Selected = map[string]bool{}
	s.changed()
}

// DuplicateSelection は選んだクリップを、それぞれの直後に複製する。
func (s *Store) DuplicateSelection() {
	if len(s.Selected) == 0 {
		return
	}
	ids := s.Selected
	fresh := map[string]bool{}
	s.Edit(func(p *model.Project) {
		for i := range p.Tracks {
			var copies []model.Clip
			for _, c := range p.Tracks[i].Clips {
				if ids[c.ID] {
					d := c
					d.Content = c.Content.Clone()
					d.ID = model.NewID()
					d.Start = p.Canvas.Snap(c.End())
					fresh[d.ID] = true
					copies = append(copies, d)
				}
			}
			p.Tracks[i].Clips = append(p.Tracks[i].Clips, copies...)
			sortClips(&p.Tracks[i])
		}
	})
	s.Selected = fresh
	s.changed()
}

// MergedRanges は選んだクリップが占める時間。重なりはひとつにまとめる。
func (s *Store) MergedRanges(ids map[string]bool) []model.Range {
	var rs []model.Range
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			if ids[c.ID] {
				rs = append(rs, model.Range{Start: c.Start, End: c.End()})
			}
		}
	}
	return model.MergeRanges(rs)
}

// RippleDeleteSelection は選んだクリップを消し、空いた時間ぶん全トラックの後ろを詰める。
func (s *Store) RippleDeleteSelection() {
	ids := s.Selected
	ranges := s.MergedRanges(ids)
	if len(ranges) == 0 {
		return
	}
	s.Edit(func(p *model.Project) {
		s.removeClips(p, ids)
		for k := len(ranges) - 1; k >= 0; k-- {
			r := ranges[k]
			for i := range p.Tracks {
				for j := range p.Tracks[i].Clips {
					if p.Tracks[i].Clips[j].Start >= r.End-eps {
						p.Tracks[i].Clips[j].Start -= r.End - r.Start
					}
				}
				sortClips(&p.Tracks[i])
			}
		}
	})
	s.Selected = map[string]bool{}
	s.changed()
}

// PackSelection は選んだクリップをトラックごとに前へ詰めて隙間をなくす。先頭は動かさない。
func (s *Store) PackSelection() {
	ids := s.Selected
	if len(ids) < 2 {
		return
	}
	s.Edit(func(p *model.Project) {
		for i := range p.Tracks {
			var sel []int
			for j, c := range p.Tracks[i].Clips {
				if ids[c.ID] {
					sel = append(sel, j)
				}
			}
			if len(sel) < 2 {
				continue
			}
			cursor := p.Tracks[i].Clips[sel[0]].End()
			for _, j := range sel[1:] {
				p.Tracks[i].Clips[j].Start = cursor
				cursor += p.Tracks[i].Clips[j].Duration
			}
			sortClips(&p.Tracks[i])
		}
	})
}

// MARK: - 分割

// SplitAtPlayhead は再生ヘッドの位置で、選んだクリップ（選んでいなければ全トラック）を切る。
func (s *Store) SplitAtPlayhead() {
	t := s.Project.Canvas.Snap(s.Playhead)
	targets := s.Selected
	produced := map[string]bool{}
	hit := false
	for _, tr := range s.Project.Tracks {
		for _, c := range tr.Clips {
			if !tr.IsLocked && (len(targets) == 0 || targets[c.ID]) && splittable(c, t) {
				hit = true
			}
		}
	}
	if !hit {
		return
	}
	s.Edit(func(p *model.Project) {
		for ti := range p.Tracks {
			if p.Tracks[ti].IsLocked {
				continue
			}
			var added []model.Clip
			for ci, c := range p.Tracks[ti].Clips {
				if (len(targets) > 0 && !targets[c.ID]) || !splittable(c, t) {
					continue
				}
				left, right := split(c, t)
				p.Tracks[ti].Clips[ci] = left
				added = append(added, right)
				produced[right.ID] = true
			}
			p.Tracks[ti].Clips = append(p.Tracks[ti].Clips, added...)
			sortClips(&p.Tracks[ti])
		}
	})
	s.Selected = produced
	s.changed()
}

func splittable(c model.Clip, t float64) bool {
	return c.Contains(t) && t-c.Start > 1e-6 && c.End()-t > 1e-6
}

func split(c model.Clip, t float64) (left, right model.Clip) {
	offset := t - c.Start
	left = c
	left.Duration = offset
	left.Fade.Out = 0
	left.Fade = left.Fade.Clamped(left.Duration)

	right = c
	right.Content = c.Content.Clone()
	right.ID = model.NewID()
	right.Start = t
	right.Duration = c.Duration - offset
	right.Fade.In = 0
	right.Fade = right.Fade.Clamped(right.Duration)
	if right.Content.Media != nil {
		right.Content.Media.SourceStart += offset
	}
	return
}

// MARK: - 移動とトリム

func (s *Store) isAudioOnly(c *model.Clip) bool {
	if c.Content.Media == nil {
		return false
	}
	a := s.Project.Asset(c.Content.Media.AssetID)
	return a != nil && a.Kind == model.AssetAudio
}

func accepts(k model.TrackKind, audioOnly bool) bool {
	if k == model.TrackAudio {
		return audioOnly
	}
	return !audioOnly
}

// Accepts はそのトラックにそのクリップを置けるか（映像と音声を取り違えないため）。
func (s *Store) Accepts(c *model.Clip, t *model.Track) bool {
	return accepts(t.Kind, s.isAudioOnly(c))
}

// MoveClips は選んだクリップをまとめて動かす。互いの位置関係は保つ。
// laneDelta は表示の順（laneOrder）で何段動かすか。1 つでも動かせなければ時間だけ動かす。
// key を渡すとドラッグ中の変更が 1 回の取り消しにまとまる。
func (s *Store) MoveClips(ids map[string]bool, delta float64, laneDelta int, laneOrder []string, key string) {
	type moving struct {
		clip  model.Clip
		track string
	}
	var ms []moving
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			if ids[c.ID] {
				if t.IsLocked {
					return
				}
				ms = append(ms, moving{c, t.ID})
			}
		}
	}
	if len(ms) == 0 {
		return
	}
	earliest := math.Inf(1)
	for _, m := range ms {
		earliest = min(earliest, m.clip.Start)
	}
	delta = max(delta, -earliest)

	targets := map[string]string{}
	if laneDelta != 0 {
		for _, m := range ms {
			from := slices.Index(laneOrder, m.track)
			to := from + laneDelta
			if from < 0 || to < 0 || to >= len(laneOrder) {
				targets = nil
				break
			}
			ti := s.TrackIndex(laneOrder[to])
			if ti < 0 || s.Project.Tracks[ti].IsLocked || !s.Accepts(&m.clip, &s.Project.Tracks[ti]) {
				targets = nil
				break
			}
			targets[m.clip.ID] = laneOrder[to]
		}
	}
	if math.Abs(delta) < eps && len(targets) == 0 {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		for i := range p.Tracks {
			p.Tracks[i].Clips = slices.DeleteFunc(p.Tracks[i].Clips, func(c model.Clip) bool { return ids[c.ID] })
		}
		for _, m := range ms {
			c := m.clip
			c.Start = p.Canvas.Snap(max(0, c.Start+delta))
			dest := m.track
			if t, ok := targets[c.ID]; ok {
				dest = t
			}
			for i := range p.Tracks {
				if p.Tracks[i].ID == dest {
					p.Tracks[i].Clips = append(p.Tracks[i].Clips, c)
				}
			}
		}
		for i := range p.Tracks {
			sortClips(&p.Tracks[i])
		}
	})
}

// MaxDuration は素材の残り尺を踏まえた、そのクリップが取り得る最大長。
func (s *Store) MaxDuration(c *model.Clip) float64 {
	if c.Content.Media == nil {
		return math.Inf(1)
	}
	a := s.Project.Asset(c.Content.Media.AssetID)
	if a == nil || a.Kind == model.AssetImage {
		return math.Inf(1)
	}
	return max(s.Project.Canvas.FrameDuration(), a.Duration-c.Content.Media.SourceStart)
}

// TrimLeft はクリップの頭を newStart へ動かす（尻は動かない）。素材の頭より前には戻せない。
func (s *Store) TrimLeft(id string, newStart float64, key string) {
	ti, ci := s.Locate(id)
	if ti < 0 || s.Project.Tracks[ti].IsLocked {
		return
	}
	c := s.Project.Tracks[ti].Clips[ci]
	cv := s.Project.Canvas
	d := cv.Snap(max(0, newStart)) - c.Start
	if c.Content.Media != nil {
		d = max(d, -c.Content.Media.SourceStart)
	}
	d = min(d, c.Duration-cv.FrameDuration())
	if math.Abs(d) < eps {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		ti, ci := s.Locate(id)
		c := &p.Tracks[ti].Clips[ci]
		c.Start += d
		c.Duration -= d
		c.Fade = c.Fade.Clamped(c.Duration)
		if c.Content.Media != nil {
			m := *c.Content.Media
			m.SourceStart = max(0, m.SourceStart+d)
			c.Content.Media = &m
		}
		sortClips(&p.Tracks[ti])
	})
}

// TrimRight はクリップの尻を newEnd へ動かす。素材の残り尺より長くはできない。
func (s *Store) TrimRight(id string, newEnd float64, key string) {
	ti, ci := s.Locate(id)
	if ti < 0 || s.Project.Tracks[ti].IsLocked {
		return
	}
	c := s.Project.Tracks[ti].Clips[ci]
	cv := s.Project.Canvas
	d := min(s.MaxDuration(&c), max(cv.FrameDuration(), cv.Snap(newEnd)-c.Start))
	if math.Abs(d-c.Duration) < eps {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		c := &p.Tracks[ti].Clips[ci]
		c.Duration = d
		c.Fade = c.Fade.Clamped(d)
	})
}

// MARK: - 属性

// UpdateClip はクリップ 1 本を書き換える。
func (s *Store) UpdateClip(id, key string, body func(c *model.Clip)) {
	if ti, _ := s.Locate(id); ti < 0 {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		ti, ci := s.Locate(id)
		body(&p.Tracks[ti].Clips[ci])
	})
}

// UpdateSelected は選んだクリップをまとめて書き換える。
func (s *Store) UpdateSelected(key string, body func(c *model.Clip)) {
	if len(s.Selected) == 0 {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		for _, c := range s.SelectedClips() {
			body(c)
		}
	})
}

// SetTextProp は選んだテキストクリップの props を書き換える。
func (s *Store) SetTextProp(propKey string, v model.PropValue, key string) {
	s.SetTextPropOn(s.Selected, propKey, v, key)
}

// SetTextPropOn は ids のテキストクリップの props を書き換える。
func (s *Store) SetTextPropOn(ids map[string]bool, propKey string, v model.PropValue, key string) {
	if len(ids) == 0 {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) {
		for ti := range p.Tracks {
			for ci := range p.Tracks[ti].Clips {
				c := &p.Tracks[ti].Clips[ci]
				if !ids[c.ID] || c.Content.Text == nil {
					continue
				}
				c.Content = c.Content.Clone()
				if c.Content.Text.Props == nil {
					c.Content.Text.Props = map[string]model.PropValue{}
				}
				c.Content.Text.Props[propKey] = v
			}
		}
	})
}

// ResetTextProp は上書きを外してテンプレートの既定値に戻す。
func (s *Store) ResetTextProp(propKey string) {
	s.UpdateSelected("", func(c *model.Clip) {
		if c.Content.Text == nil {
			return
		}
		c.Content = c.Content.Clone()
		delete(c.Content.Text.Props, propKey)
	})
}

// Retemplate は選んだテキストクリップのテンプレートを替える。key の合う props は引き継ぐ。
func (s *Store) Retemplate(templateID string) {
	t := s.Project.Template(templateID)
	if t == nil {
		return
	}
	s.UpdateSelected("", func(c *model.Clip) {
		if c.Content.Text == nil {
			return
		}
		c.Content = c.Content.Clone()
		c.Content.Text.TemplateID = templateID
		maps.DeleteFunc(c.Content.Text.Props, func(k string, _ model.PropValue) bool { return t.PropDef(k) == nil })
	})
}

// MARK: - トラック

func (s *Store) AddTrack(kind model.TrackKind) {
	n := 1
	for _, t := range s.Project.Tracks {
		if t.Kind == kind {
			n++
		}
	}
	label := "映像"
	if kind == model.TrackAudio {
		label = "音声"
	}
	s.Edit(func(p *model.Project) {
		p.Tracks = append(p.Tracks, model.Track{ID: model.NewID(), Name: fmt.Sprintf("%s %d", label, n), Kind: kind, Clips: []model.Clip{}})
	})
}

func (s *Store) RemoveTrack(id string) {
	if s.TrackIndex(id) < 0 {
		return
	}
	s.Edit(func(p *model.Project) {
		p.Tracks = slices.DeleteFunc(p.Tracks, func(t model.Track) bool { return t.ID == id })
	})
}

// MoveTrack はトラックを offset だけ動かす（重なり順が変わる。後ろのトラックが前面）。
func (s *Store) MoveTrack(id string, offset int) {
	i := s.TrackIndex(id)
	j := i + offset
	if i < 0 || j < 0 || j >= len(s.Project.Tracks) {
		return
	}
	s.Edit(func(p *model.Project) { p.Tracks[i], p.Tracks[j] = p.Tracks[j], p.Tracks[i] })
}

// UpdateTrack はトラックの属性（名前・ミュート・非表示・ロック）を書き換える。
func (s *Store) UpdateTrack(id string, body func(t *model.Track)) {
	i := s.TrackIndex(id)
	if i < 0 {
		return
	}
	s.Edit(func(p *model.Project) { body(&p.Tracks[i]) })
}

// MARK: - テンプレート

// UpsertTemplate はテンプレートを保存する。既存のものなら、props の key の変更・削除を
// ノードの参照と、使っている全クリップの上書き値へ反映する。
func (s *Store) UpsertTemplate(t model.TextTemplate) {
	s.Edit(func(p *model.Project) {
		i := slices.IndexFunc(p.TextTemplates, func(x model.TextTemplate) bool { return x.ID == t.ID })
		if i < 0 {
			p.TextTemplates = append(p.TextTemplates, t)
			return
		}
		old := p.TextTemplates[i]
		nt := t.ReconcilingProps(old)
		p.TextTemplates[i] = nt
		for ti := range p.Tracks {
			for ci := range p.Tracks[ti].Clips {
				c := &p.Tracks[ti].Clips[ci]
				if c.Content.Text != nil && c.Content.Text.TemplateID == nt.ID {
					m := c.Content.Text.Migrating(old, nt)
					c.Content = model.ClipContent{Text: &m}
				}
			}
		}
	})
}

func (s *Store) DuplicateTemplate(id string) {
	t := s.Project.Template(id)
	if t == nil {
		return
	}
	c := t.Duplicated(t.Name + " のコピー")
	s.Edit(func(p *model.Project) { p.TextTemplates = append(p.TextTemplates, c) })
}

// RemoveTemplate はテンプレートを消す。使っているクリップがあれば消さない。
func (s *Store) RemoveTemplate(id string) bool {
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			if c.Content.Text != nil && c.Content.Text.TemplateID == id {
				s.Message = "このテンプレートは使用中です。"
				s.changed()
				return false
			}
		}
	}
	s.Edit(func(p *model.Project) {
		p.TextTemplates = slices.DeleteFunc(p.TextTemplates, func(t model.TextTemplate) bool { return t.ID == id })
	})
	return true
}

// MARK: - キャンバスと書き出す範囲

func (s *Store) SetCanvas(w, h, fps int) {
	if w <= 0 || h <= 0 || fps <= 0 {
		return
	}
	s.Edit(func(p *model.Project) { p.Canvas.Width, p.Canvas.Height, p.Canvas.FPS = w, h, fps })
}

// SetOutputStart は書き出す範囲の頭を動かす（尻は据え置き）。
func (s *Store) SetOutputStart(t float64, key string) {
	end := s.Project.OutputEnd()
	fd := s.Project.Canvas.FrameDuration()
	s.applyOutputRange(s.Project.Canvas.Snap(min(max(0, t), end-fd)), end, key)
}

// SetOutputEnd は書き出す範囲の尻を動かす（頭は据え置き）。
func (s *Store) SetOutputEnd(t float64, key string) {
	start := s.Project.OutputStart()
	fd := s.Project.Canvas.FrameDuration()
	s.applyOutputRange(start, s.Project.Canvas.Snap(max(t, start+fd)), key)
}

// ResetOutputRange は範囲をクリップ追従に戻す。
func (s *Store) ResetOutputRange() {
	if s.Project.OutputRange == nil {
		return
	}
	s.Edit(func(p *model.Project) { p.OutputRange = nil })
}

func (s *Store) applyOutputRange(start, end float64, key string) {
	next := model.OutputRange{Start: start, End: max(start+s.Project.Canvas.FrameDuration(), end)}
	if r := s.Project.OutputRange; r != nil && *r == next {
		return
	}
	s.EditCoalescing(key, func(p *model.Project) { p.OutputRange = &next })
}
