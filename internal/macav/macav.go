// Package macav は macOS の録音（AVFoundation）と端末内の書き起こし（Speech）を Go から使う
// native module。中身は swift/ の Swift。
//
// Swift の実装が無い OS（Linux・Windows）では、NewRecorder と NewTranscriber が
// errors.ErrUnsupported を返す。アプリはそのときボタンを出さないだけで、ビルドも起動もできる。
package macav

import (
	"context"
	"io"

	"github.com/egoist/mygo/native"
)

var (
	// ErrDenied はマイク（または音声認識）の利用が許されていない。
	ErrDenied = native.NewError("denied")
	// ErrUnsupportedLocale はその言語の書き起こしができない。
	ErrUnsupportedLocale = native.NewError("unsupported_locale")
	// ErrNoModel はその言語の言語モデルが入っていない（InstallModel で入れる）。
	ErrNoModel = native.NewError("no_model")
)

// Recorder はマイクの録音。
//
//mygo:native
type Recorder interface {
	// Access はマイクを使ってよいかを確かめ、まだなら OS に尋ねてもらう。許されたら true。
	Access(ctx context.Context) (bool, error)
	// Start は既定の入力から path へ 24bit の WAV で録り始める。録りながら、直近のピーク（0…1）で
	// level を呼ぶ。書くのは path だけで、変換も一時ファイルも挟まない。
	Start(path string, level func(peak float64)) (Recording, error)
}

// Recording は録音中の 1 本。
type Recording interface {
	io.Closer
	// Stop は録音を終えてファイルを閉じ、録った秒数を返す。2 度目からは何もしない。
	Stop() (float64, error)
}

// Transcriber は端末内の書き起こし（SpeechAnalyzer。macOS 26 から）。
//
//mygo:native
type Transcriber interface {
	// Locales は書き起こせる言語（BCP 47。"ja-JP" など）。
	Locales(ctx context.Context) ([]string, error)
	// ModelInstalled はその言語の言語モデルが入っているか。
	ModelInstalled(ctx context.Context, locale string) (bool, error)
	// InstallModel はその言語の言語モデルを OS に取り寄せてもらう（数百 MB のことがある）。
	// 進み具合（0…1）で progress を呼ぶ。
	InstallModel(ctx context.Context, locale string, progress func(fraction float64)) error
	// Begin は書き起こしを始める。音は Session.Feed で渡す。
	Begin(ctx context.Context, locale string) (Session, error)
}

// SampleRate は Session.Feed に渡す音の速さ（モノラル）。
const SampleRate = 16000

// Session は 1 回の書き起こし。
type Session interface {
	io.Closer
	// Feed は at 秒からの音（SampleRate のモノラル、-1…1）を渡す。順に、隙間なく渡す。
	Feed(samples []float32, at float64) error
	// Finish は音を渡し終えたことを伝え、聞き取った語を時刻の順に返す。
	Finish(ctx context.Context) ([]Word, error)
}

// Word は聞き取った語（日本語なら文節に近い）と、その時刻（秒。Feed の at と同じ物差し）。
type Word struct {
	// Text は認識器が返したままの文字列。前後の空白も含む（英語の語間を保つため）。
	Text       string
	Start, End float64
}
