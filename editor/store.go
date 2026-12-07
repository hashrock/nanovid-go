// Package editor は編集の状態と操作。プロジェクト・選択・再生ヘッド・取り消しの履歴を持つ。
//
// 画面にも OS にも触らない（素材を調べる Probe だけはファイルを読む）。画面は Changed で
// 変更を知り、描き直す。操作は Swift 版の EditorStore / EditorCommands と同じ意味にしてある。
package editor

import (
	"maps"
	"slices"

	"github.com/hashrock/nanovid-go/model"
)

// UndoLimit は取り消せる回数。履歴はプロジェクトの複製（素材の中身は持たない）なので軽い。
const UndoLimit = 200

// Store は 1 つのプロジェクトの編集状態。メインスレッドからだけ使う。
type Store struct {
	Project model.Project
	// Base は素材の相対パスの起点。Path は保存先（パッケージのディレクトリか JSON）。
	Base, Path string

	// Selected は選んでいるクリップの ID。
	Selected map[string]bool
	// SelectedTrack は最後に触ったトラック。
	SelectedTrack string
	// Playhead は再生ヘッドの時刻（秒、タイムライン上）。
	Playhead float64
	// ExtractStart は切り抜きの開始の印。打っていなければ nil。
	ExtractStart *float64
	// Message は最後の操作で伝えたいこと（エラーなど）。
	Message string
	// Dirty は保存してから変えたか。
	Dirty bool
	// Version はプロジェクトを書き換えるたびに増える（取り消し・やり直しも）。
	// 選択や再生ヘッドだけの変更では増えない。描き直すかを決めるのに使う。
	Version int

	undo, redo  []model.Project
	coalesceKey string

	// Changed は状態が変わるたびに呼ばれる（画面の描き直し）。
	Changed func()
}

// New は編集を始める。
func New(p model.Project, base, path string) *Store {
	return &Store{Project: p, Base: base, Path: path, Selected: map[string]bool{}}
}

func (s *Store) changed() {
	if s.Changed != nil {
		s.Changed()
	}
}

// Notify は選択や再生ヘッドなど、履歴に残らない変更を知らせる。
func (s *Store) Notify() { s.changed() }

// checkpoint はいまの状態を取り消しの履歴に積む。
func (s *Store) checkpoint() {
	s.undo = append(s.undo, s.Project.Clone())
	if len(s.undo) > UndoLimit {
		s.undo = s.undo[1:]
	}
	s.redo = nil
	s.coalesceKey = ""
}

// Edit はプロジェクトを書き換える。取り消せる。
func (s *Store) Edit(body func(p *model.Project)) { s.EditCoalescing("", body) }

// EditCoalescing は key が前回と同じなら履歴を積まずに書き換える。
// ドラッグや文字入力のような連続した変更を、1 回の取り消しにまとめる。
func (s *Store) EditCoalescing(key string, body func(p *model.Project)) {
	if key == "" || key != s.coalesceKey || len(s.undo) == 0 {
		s.checkpoint()
	}
	s.coalesceKey = key
	body(&s.Project)
	s.Version++
	s.Dirty = true
	s.prune()
	s.changed()
}

// EndCoalescing は連続した変更の区切り。次の変更は新しく履歴を積む。
func (s *Store) EndCoalescing() { s.coalesceKey = "" }

func (s *Store) CanUndo() bool { return len(s.undo) > 0 }
func (s *Store) CanRedo() bool { return len(s.redo) > 0 }

func (s *Store) Undo() {
	if len(s.undo) == 0 {
		return
	}
	s.redo = append(s.redo, s.Project.Clone())
	s.Project = s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	s.coalesceKey = ""
	s.Version++
	s.Dirty = true
	s.prune()
	s.changed()
}

func (s *Store) Redo() {
	if len(s.redo) == 0 {
		return
	}
	s.undo = append(s.undo, s.Project.Clone())
	s.Project = s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	s.coalesceKey = ""
	s.Version++
	s.Dirty = true
	s.prune()
	s.changed()
}

// prune は無くなったクリップを選択から外す。
func (s *Store) prune() {
	alive := map[string]bool{}
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			alive[c.ID] = true
		}
	}
	maps.DeleteFunc(s.Selected, func(id string, _ bool) bool { return !alive[id] })
}

// Save は Path へ保存する。Path が JSON ならそのファイル、そうでなければパッケージ。
func (s *Store) Save() error {
	if err := model.SaveTo(s.Project, s.Path); err != nil {
		return err
	}
	s.Dirty = false
	s.changed()
	return nil
}

// MARK: - 探す

// Locate はクリップのトラックとクリップの位置。無ければ -1。
func (s *Store) Locate(id string) (ti, ci int) {
	for ti, t := range s.Project.Tracks {
		for ci, c := range t.Clips {
			if c.ID == id {
				return ti, ci
			}
		}
	}
	return -1, -1
}

// Clip は ID のクリップ。無ければ nil。
func (s *Store) Clip(id string) *model.Clip {
	ti, ci := s.Locate(id)
	if ti < 0 {
		return nil
	}
	return &s.Project.Tracks[ti].Clips[ci]
}

// TrackIndex はトラックの位置。無ければ -1。
func (s *Store) TrackIndex(id string) int {
	return slices.IndexFunc(s.Project.Tracks, func(t model.Track) bool { return t.ID == id })
}

// SelectedIDs は選んでいるクリップの ID を、タイムラインの順に。
func (s *Store) SelectedIDs() []string {
	var out []string
	for _, t := range s.Project.Tracks {
		for _, c := range t.Clips {
			if s.Selected[c.ID] {
				out = append(out, c.ID)
			}
		}
	}
	return out
}

// SelectedClips は選んでいるクリップ（複製ではなく、いまのプロジェクトのもの）。
func (s *Store) SelectedClips() []*model.Clip {
	var out []*model.Clip
	for ti := range s.Project.Tracks {
		for ci := range s.Project.Tracks[ti].Clips {
			if s.Selected[s.Project.Tracks[ti].Clips[ci].ID] {
				out = append(out, &s.Project.Tracks[ti].Clips[ci])
			}
		}
	}
	return out
}

func sortClips(t *model.Track) {
	slices.SortStableFunc(t.Clips, func(a, b model.Clip) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
}
