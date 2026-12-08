package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectFileName は .nanovid パッケージの中の編集内容。
const ProjectFileName = "project.json"

// Load は .nanovid（パッケージのディレクトリ、または古い形式の JSON 1 ファイル）を読む。
// 返す base は素材の相対パスの起点（書類のあるディレクトリ）。
//
// パッケージに埋め込んだ素材（embedded）のパスは、パッケージからの相対なので
// 絶対パスに直して embedded を外す。Swift 版の ProjectIO と同じ扱い。
func Load(path string) (p Project, base string, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return p, "", err
	}
	file := abs
	info, err := os.Stat(abs)
	if err != nil {
		return p, "", err
	}
	if info.IsDir() {
		file = filepath.Join(abs, ProjectFileName)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return p, "", err
	}
	p, err = Decode(data)
	if err != nil {
		return p, "", fmt.Errorf("%s: %w", file, err)
	}
	base = filepath.Dir(abs)
	for i := range p.Assets {
		a := &p.Assets[i]
		if a.Embedded != nil && *a.Embedded && !filepath.IsAbs(a.Path) {
			a.Path = filepath.Join(abs, a.Path)
		}
		a.Embedded = nil
	}
	return p, base, nil
}

// Decode は project.json を読む。
func Decode(data []byte) (Project, error) {
	var p Project
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&p); err != nil {
		return p, err
	}
	if p.Canvas.FPS <= 0 || p.Canvas.Width <= 0 || p.Canvas.Height <= 0 {
		return p, fmt.Errorf("キャンバスの大きさかコマの速さが正でない: %+v", p.Canvas)
	}
	return p, nil
}

// Encode は project.json を書く。キーの並びは Swift 版の .sortedKeys と同じではないが、
// 読み書きの互換には関係しない。
func Encode(p Project) ([]byte, error) {
	p = p.Clone()
	fillEmpty(&p)
	return json.MarshalIndent(p, "", "  ")
}

// Save は .nanovid パッケージ（ディレクトリ）に書く。
func Save(p Project, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := Encode(embedding(p, dir))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ProjectFileName), data, 0o644)
}

// SaveTo は path へ保存する。.json で終われば JSON 1 ファイル、それ以外は .nanovid パッケージ。
// 書きかけで落ちても前の版が壊れないよう、隣に書いてから置き換える。
func SaveTo(p Project, path string) error {
	file := path
	if filepath.Ext(path) != ".json" {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return err
		}
		file = filepath.Join(path, ProjectFileName)
		p = embedding(p, path)
	}
	data, err := Encode(p)
	if err != nil {
		return err
	}
	tmp := file + ".saving"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// embedding はパッケージ dir の中にある素材（録音）を、パッケージからの相対パスにして
// embedded を付けた写しを返す。パッケージごと動かしても素材を見失わない（Swift 版の
// ProjectIO と同じ）。読むときは Load が絶対パスに戻す。p の素材は書き換えない。
func embedding(p Project, dir string) Project {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return p
	}
	prefix := abs + string(filepath.Separator)
	assets := make([]Asset, len(p.Assets))
	copy(assets, p.Assets)
	yes := true
	for i := range assets {
		a := &assets[i]
		if filepath.IsAbs(a.Path) && strings.HasPrefix(filepath.Clean(a.Path), prefix) {
			if rel, err := filepath.Rel(abs, a.Path); err == nil {
				a.Path, a.Embedded = filepath.ToSlash(rel), &yes
			}
		}
	}
	p.Assets = assets
	return p
}

// fillEmpty は空の一覧と表を null でなく [] と {} で書くようにする。
// Swift 版はこれらを省けない値として読むので、null だと開けない（「データが見つからない」）。
func fillEmpty(p *Project) {
	if p.Assets == nil {
		p.Assets = []Asset{}
	}
	if p.Tracks == nil {
		p.Tracks = []Track{}
	}
	if p.TextTemplates == nil {
		p.TextTemplates = []TextTemplate{}
	}
	for i := range p.TextTemplates {
		t := &p.TextTemplates[i]
		if t.Nodes == nil {
			t.Nodes = []TemplateNode{}
		}
		if t.Props == nil {
			t.Props = []PropDef{}
		}
	}
	for i := range p.Tracks {
		t := &p.Tracks[i]
		if t.Clips == nil {
			t.Clips = []Clip{}
		}
		for j := range t.Clips {
			if x := t.Clips[j].Content.Text; x != nil && x.Props == nil {
				x.Props = map[string]PropValue{}
			}
		}
	}
}
