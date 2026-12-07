package editor

import (
	"encoding/json"
	"slices"

	"github.com/hashrock/nanovid-go/model"
)

// ClipboardType はクリップボードに載せるときの形式（Swift 版と同じ名前・同じ JSON）。
const ClipboardType = "com.hashrock.nanovid.clips"

// Payload はクリップボードに載せる中身。クリップだけでは貼った先で復元できないので、
// 参照している素材とテンプレートも一緒に運ぶ（別のプロジェクトへ貼っても消えない）。
type Payload struct {
	Entries   []PayloadEntry       `json:"entries"`
	Assets    []model.Asset        `json:"assets"`
	Templates []model.TextTemplate `json:"templates"`
}

// PayloadEntry はクリップ 1 本と、元のトラック（貼り先を選ぶ手がかり）。
type PayloadEntry struct {
	Clip      model.Clip      `json:"clip"`
	TrackName string          `json:"trackName"`
	TrackKind model.TrackKind `json:"trackKind"`
}

// MakePayload は選んだクリップから中身を組み立てる。
func (s *Store) MakePayload(ids map[string]bool) *Payload {
	var p Payload
	assets, templates := map[string]bool{}, map[string]bool{}
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			if !ids[c.ID] {
				continue
			}
			p.Entries = append(p.Entries, PayloadEntry{Clip: c, TrackName: t.Name, TrackKind: t.Kind})
			if c.Content.Media != nil {
				assets[c.Content.Media.AssetID] = true
			}
			if c.Content.Text != nil {
				templates[c.Content.Text.TemplateID] = true
			}
		}
	}
	if len(p.Entries) == 0 {
		return nil
	}
	slices.SortStableFunc(p.Entries, func(a, b PayloadEntry) int { return cmpFloat(a.Clip.Start, b.Clip.Start) })
	for _, a := range s.Project.Assets {
		if assets[a.ID] {
			p.Assets = append(p.Assets, a)
		}
	}
	for _, t := range s.Project.TextTemplates {
		if templates[t.ID] {
			p.Templates = append(p.Templates, t)
		}
	}
	return &p
}

// CopyText は選んだクリップをクリップボードに載せる JSON。選んでいなければ空。
func (s *Store) CopyText() string {
	p := s.MakePayload(s.Selected)
	if p == nil {
		return ""
	}
	b, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(b)
}

// ParsePayload はクリップボードの JSON を読む。nanovid のものでなければ nil。
func ParsePayload(text string) *Payload {
	var p Payload
	if json.Unmarshal([]byte(text), &p) != nil || len(p.Entries) == 0 {
		return nil
	}
	return &p
}

// Paste は中身を再生ヘッドの位置に貼る。互いの位置関係は保つ。
func (s *Store) Paste(pl *Payload) {
	if pl == nil || len(pl.Entries) == 0 {
		return
	}
	at := s.Project.Canvas.Snap(max(0, s.Playhead))
	anchor := pl.Entries[0].Clip.Start
	for _, e := range pl.Entries {
		anchor = min(anchor, e.Clip.Start)
	}
	pasted := map[string]bool{}
	s.Edit(func(p *model.Project) {
		for _, a := range pl.Assets {
			if p.Asset(a.ID) == nil {
				p.Assets = append(p.Assets, a)
			}
		}
		for _, t := range pl.Templates {
			if p.Template(t.ID) == nil {
				p.TextTemplates = append(p.TextTemplates, t)
			}
		}
		for _, e := range pl.Entries {
			ti := pasteTarget(e, p, s.SelectedTrack)
			if ti < 0 {
				continue
			}
			c := e.Clip
			c.Content = c.Content.Clone()
			c.ID = model.NewID()
			c.Start = p.Canvas.Snap(max(0, at+e.Clip.Start-anchor))
			p.Tracks[ti].Clips = append(p.Tracks[ti].Clips, c)
			pasted[c.ID] = true
		}
		for i := range p.Tracks {
			sortClips(&p.Tracks[i])
		}
	})
	if len(pasted) > 0 {
		s.Selected = pasted
		s.changed()
	}
}

// pasteTarget は貼り先のトラック。元と同じ名前 → 選んでいるトラック → 同じ種類の最初、の順。
// どれもロックしていないものに限る。
func pasteTarget(e PayloadEntry, p *model.Project, selected string) int {
	ok := func(t model.Track) bool { return t.Kind == e.TrackKind && !t.IsLocked }
	if i := slices.IndexFunc(p.Tracks, func(t model.Track) bool { return ok(t) && t.Name == e.TrackName }); i >= 0 {
		return i
	}
	if i := slices.IndexFunc(p.Tracks, func(t model.Track) bool { return ok(t) && t.ID == selected }); i >= 0 {
		return i
	}
	return slices.IndexFunc(p.Tracks, ok)
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
