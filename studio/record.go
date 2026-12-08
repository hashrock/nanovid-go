package studio

import (
	"context"
	"errors"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/macav"
)

// recorder はマイクの録音の状態。Options.Recorder が無い（Linux など）なら録音の操作は出さない。
type recorder struct {
	on      *ui.Signal[bool]
	level   *ui.Signal[float64] // 直近のピーク（0…1）
	elapsed *ui.Signal[float64] // 録った秒数
	since   time.Time
	r       macav.Recording
	path    string
	anchor  float64 // 録り始めた再生ヘッド。止めたらここへ置く
}

func newRecorder() *recorder {
	return &recorder{on: ui.NewSignal(false), level: ui.NewSignal(0.0), elapsed: ui.NewSignal(0.0)}
}

// CanRecord は録音できるか（macOS で、録音の部品があるとき）。
func (st *Studio) CanRecord() bool { return st.o.Recorder != nil }

// Recording は録音中か。
func (st *Studio) Recording() bool { return st.rec.on.Peek() }

// ToggleRecording は録音を始めるか、止めてタイムラインに置く。
//
// 録音はプロジェクト（.nanovid パッケージ）の中の Recordings/ に書く（Swift 版と同じ）。
// まだ保存していなければ、先に保存先を選んでもらう。
func (st *Studio) ToggleRecording() {
	if st.rec.on.Peek() {
		st.stopRecording()
		return
	}
	rc := st.o.Recorder
	if rc == nil {
		return
	}
	if p := st.prev.Peek(); p != nil {
		p.Pause()
	}
	path, err := st.St.RecordingPath(time.Now())
	if errors.Is(err, editor.ErrNeedPackage) {
		st.ctx.Toast("録音はプロジェクトの中に保存されます。先に保存先を選んでください")
		st.saveAs(func() {
			if _, err := st.St.RecordingPath(time.Now()); err == nil {
				st.ToggleRecording()
			}
		})
		return
	}
	if err != nil {
		st.fail("録音を始められない", err)
		return
	}
	anchor := st.St.Playhead
	c := st.ctx
	go func() {
		ok, err := rc.Access(context.Background())
		c.Post(func() {
			if err == nil && !ok {
				err = errors.New("マイクへのアクセスが許可されていません。システム設定 > プライバシーとセキュリティ > マイク で許可してください")
			}
			if err != nil {
				st.fail("録音を始められない", err)
				return
			}
			st.startRecording(rc, path, anchor)
		})
	}()
}

func (st *Studio) startRecording(rc macav.Recorder, path string, anchor float64) {
	if st.rec.on.Peek() {
		return
	}
	c := st.ctx
	since := time.Now()
	r, err := rc.Start(path, func(peak float64) {
		c.Post(func() {
			if st.rec.on.Peek() {
				st.rec.level.Set(peak)
				st.rec.elapsed.Set(time.Since(since).Seconds())
			}
		})
	})
	if err != nil {
		st.fail("録音を始められない", err)
		return
	}
	st.rec.r, st.rec.path, st.rec.anchor, st.rec.since = r, path, anchor, since
	st.rec.level.Set(0)
	st.rec.elapsed.Set(0)
	st.rec.on.Set(true)
	st.bump()
}

func (st *Studio) stopRecording() {
	if !st.rec.on.Peek() {
		return
	}
	_, err := st.rec.r.Stop()
	st.rec.r.Close()
	st.rec.r = nil
	st.rec.on.Set(false)
	st.rec.level.Set(0)
	if err != nil {
		st.fail("録音を止められない", err)
		return
	}
	a, err := editor.Probe(st.rec.path)
	if err != nil {
		st.fail("録った音を読めない", err)
		return
	}
	a.DisplayName = "録音 " + st.rec.since.Format("15:04:05")
	if id := st.St.PlaceRecording(a, st.rec.anchor); id != "" {
		st.St.Select(id, false)
	}
	st.ctx.Toast(fmt.Sprintf("%.1f 秒録音しました", a.Duration))
}

// recordControl はツールバーの録音の操作。録音中は音量のメーターと経過を出す。
func (st *Studio) recordControl() {
	if !st.CanRecord() {
		return
	}
	// ツールバーの直下に置く（Show で包むと、触れるまで地を描かない見た目が外れる）。
	off := func() bool { return !st.rec.on.Get() }
	ui.Button("").Label("録音").Tooltip("マイクから録音して、再生ヘッドの所に置く").OnClick(st.ToggleRecording).Children(func() {
		ui.Icon(icons.Mic)
	}).Hidden(st.rec.on.Get)
	ui.Button("").Label("止める").Tooltip("録音を止めて、録り始めた所に置く").OnClick(st.ToggleRecording).Children(func() {
		ui.Icon(icons.Stop).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Danger))
	}).Hidden(off).Style(quiet)
	ui.ProgressBar(st.rec.level.Get).Label("録音の音量").Style(s.Width(60)).Hidden(off)
	ui.Text(func() string { return clock(st.rec.elapsed.Get()) }).Style(tabular, s.FontSize(12), s.TextColor(s.Palette.Danger)).Hidden(off)
}

// exportRecordingsDialog は録音を選んだフォルダへ写す（ids が空ならすべて）。
func (st *Studio) exportRecordingsDialog(ids []string) {
	h := st.o.Host
	if h == nil {
		return
	}
	h.ChooseFolder("録音を書き出す先", func(folder string) {
		if folder != "" {
			st.writeRecordings(ids, folder)
		}
	})
}

func (st *Studio) writeRecordings(ids []string, folder string) {
	written, err := st.St.ExportRecordings(ids, folder)
	if err != nil {
		st.fail("録音を書き出せない", err)
		return
	}
	st.ctx.Toast(fmt.Sprintf("録音を %d 個書き出しました", len(written)))
}
