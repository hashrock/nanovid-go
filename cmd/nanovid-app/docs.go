package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"github.com/hashrock/nanovid-go/internal/docfiles"
	"github.com/hashrock/nanovid-go/model"
)

// docs は iPad で書類と素材をその場で開く手立て（internal/docfiles）。ほかの OS では nil で、
// MyGo のダイアログを使う。
var docs = newDocs()

type docAccess struct {
	picker docfiles.Picker
	// marks は選んだファイルのブックマーク（パスごと）。素材を読み込むときに Asset.Bookmark に入れる。
	marks map[string][]byte
}

func newDocs() *docAccess {
	p, err := docfiles.NewPicker()
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			log.Println("書類の選択:", err)
		}
		return nil
	}
	return &docAccess{picker: p, marks: map[string][]byte{}}
}

func (d *docAccess) openFiles(win *mygo.Window, exts []string, folders, multiple bool, done func([]string)) {
	d.picker.Open(win, exts, folders, multiple, func(picked []docfiles.Picked, failed string) {
		if failed != "" {
			mygo.Dialog.Error("開けません", failed)
		}
		var paths []string
		for _, p := range picked {
			d.marks[p.Path] = p.Bookmark
			paths = append(paths, p.Path)
		}
		done(paths)
	})
}

// saveFile は保存先のフォルダを選んでもらい、その中の name を保存先にする（iOS の選択画面は
// 名前を付けて保存する形を持たない）。done が保存し終えたら、.nanovid なら次の起動で開き直す。
func (d *docAccess) saveFile(win *mygo.Window, name string, done func(string)) {
	d.openFiles(win, nil, true, false, func(p []string) {
		if len(p) == 0 {
			done("")
			return
		}
		path := filepath.Join(p[0], name)
		done(path)
		if filepath.Ext(path) == ".nanovid" {
			if _, err := os.Stat(path); err == nil {
				d.remember(path)
			}
		}
	})
}

// opened は書類を開いたときに呼ぶ。素材のブックマークからアクセスを取り戻し、
// 次の起動で開き直すよう覚える。
func (d *docAccess) opened(path string, p *model.Project) {
	for i := range p.Assets {
		a := &p.Assets[i]
		if len(a.Bookmark) == 0 {
			continue
		}
		r, err := d.picker.Resolve(a.Bookmark)
		if err != nil {
			continue // Mac 版の作ったブックマークなど。パスのまま試す
		}
		a.Path = r.Path
		if len(r.Fresh) > 0 {
			a.Bookmark = r.Fresh
		}
	}
	d.remember(path)
}

// lastFile は最後に開いた書類のブックマークを置く所。
func lastFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "nanovid-go", "last-project.bookmark")
}

func (d *docAccess) remember(path string) {
	b := d.marks[path]
	if b == nil {
		var err error
		if b, err = d.picker.Bookmark(path); err != nil {
			log.Println("書類を覚えられない:", err)
			return
		}
	}
	f := lastFile()
	if f == "" {
		return
	}
	os.MkdirAll(filepath.Dir(f), 0o755)
	if err := os.WriteFile(f, b, 0o644); err != nil {
		log.Println("書類を覚えられない:", err)
	}
}

// reopenLast は iPad で、前に開いていた書類を開き直す。開けたら true。
func reopenLast() bool {
	if docs == nil {
		return false
	}
	b, err := os.ReadFile(lastFile())
	if err != nil {
		return false
	}
	r, err := docs.picker.Resolve(b)
	if err != nil {
		log.Println("前の書類を開けない:", err)
		return false
	}
	if _, err := os.Stat(r.Path); err != nil {
		return false
	}
	docs.marks[r.Path] = b
	if len(r.Fresh) > 0 {
		docs.marks[r.Path] = r.Fresh
	}
	openProject(r.Path)
	return true
}
