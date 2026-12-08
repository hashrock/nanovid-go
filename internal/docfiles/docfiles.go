// Package docfiles は iPad（iOS）で書類と素材をその場で開く native module。中身は swift/ の Swift。
//
// MyGo の Dialog.Open は iOS では選んだファイルの写しを渡すので、.nanovid の書類（パッケージ）を
// 開いて保存し直すことも、書類が指す素材を開き直すこともできない。ここでは UIDocumentPicker を
// その場で開くように出し、security-scoped な URL へのアクセスを始めて、パスとブックマークを返す。
// ブックマークは書類（素材ごと）やアプリの設定に残し、次に開くときに Resolve でアクセスを取り戻す。
//
// iOS のほか（macOS・Linux）には実装が無く、NewPicker は errors.ErrUnsupported を返す。
// そのときアプリは MyGo のダイアログを使う。
package docfiles

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/native"
)

// ErrStale はブックマークの指す先が見つからない（消された・動いて追えない）。
var ErrStale = native.NewError("stale")

// Picker は書類と素材をその場で開く。
//
//mygo:native
//mygo:mainthread
type Picker interface {
	// Open は書類の選択画面を出す。exts は選べる拡張子（"nanovid" はパッケージの書類）。
	// folders ならフォルダを選ぶ。選ぶかやめると done を呼ぶ（やめたら picked は空、err は ""）。
	// 選んだものへのアクセスは始めてあり、Release まで続く。
	Open(win *mygo.Window, exts []string, folders bool, multiple bool, done func(picked []Picked, err string))
	// Export は path のファイルを、選んでもらった場所へ移す（書き出した動画など）。
	// 終わるかやめると done を呼ぶ（やめたら saved は ""）。
	Export(win *mygo.Window, path string, done func(saved string, err string))
	// Bookmark は path（アクセス中の場所か、その中）のブックマークを作る。
	Bookmark(path string) ([]byte, error)
	// Resolve はブックマークの指す場所へのアクセスを取り戻す。古くなっていたら作り直したものを
	// Fresh に入れる（そのときは保存し直す）。
	Resolve(bookmark []byte) (Resolved, error)
	// Release は Open か Resolve で始めたアクセスを終える。
	Release(path string)
}

// Picked は選んだ 1 つ。
type Picked struct {
	Path     string
	Bookmark []byte
}

// Resolved はブックマークから取り戻した場所。
type Resolved struct {
	Path string
	// Fresh は作り直したブックマーク（古くなっていなければ空）。
	Fresh []byte
}
