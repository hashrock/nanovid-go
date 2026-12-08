package studio

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/macav"
	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/render"
)

// transcribeLocales は字幕の自動生成で選べる言語（Swift 版と同じ 2 つ）。
var transcribeLocales = []struct{ ID, Name string }{{"ja-JP", "日本語"}, {"en-US", "English"}}

// CanTranscribe は字幕の自動生成ができるか（macOS 26 以降で、書き起こしの部品があるとき）。
func (st *Studio) CanTranscribe() bool { return st.o.Transcriber != nil }

// GenerateSubtitles はタイムラインの音を端末内で書き起こし、新しいトラックに字幕として並べる。
// 言語モデルが入っていなければ、取り寄せてよいかを先に尋ねる（数百 MB のことがある）。
// done は画面のスレッドで、置いた字幕の枚数と一緒に呼ぶ。
func (st *Studio) GenerateSubtitles(locale, templateID string, done func(n int, err error)) {
	tr := st.o.Transcriber
	if tr == nil {
		done(0, errors.ErrUnsupported)
		return
	}
	if st.St.Project.ContentEnd() <= 0 {
		done(0, errors.New("タイムラインに何も置かれていません"))
		return
	}
	if st.St.Project.Template(templateID) == nil {
		done(0, errors.New("テンプレートが見つかりません"))
		return
	}
	st.run("言語モデルを確かめています", func(ctx context.Context, _ func(float64)) error {
		ok, err := tr.ModelInstalled(ctx, locale)
		if err == nil && !ok {
			return macav.ErrNoModel
		}
		return err
	}, func(err error) {
		switch {
		case errors.Is(err, macav.ErrNoModel):
			if !st.confirmModel(locale) {
				done(0, nil)
				return
			}
			st.run("言語モデルを取り寄せています", func(ctx context.Context, report func(float64)) error {
				return tr.InstallModel(ctx, locale, report)
			}, func(err error) {
				if err != nil {
					done(0, err)
					return
				}
				st.transcribe(tr, locale, templateID, done)
			})
		case err != nil:
			done(0, err)
		default:
			st.transcribe(tr, locale, templateID, done)
		}
	})
}

func (st *Studio) confirmModel(locale string) bool {
	h := st.o.Host
	if h == nil {
		return false
	}
	name := locale
	for _, l := range transcribeLocales {
		if l.ID == locale {
			name = l.Name
		}
	}
	return h.Confirm(fmt.Sprintf("%sの言語モデルをダウンロードしますか？", name),
		"字幕の自動生成には、端末内で使う言語モデルが必要です。初回だけ、数百 MB ほどのダウンロードが行われることがあります。",
		"ダウンロード")
}

func (st *Studio) transcribe(tr macav.Transcriber, locale, templateID string, done func(int, error)) {
	proj := st.St.Project.Clone()
	base := st.St.Base
	var lines []editor.SubtitleLine
	st.run("字幕を作っています（聞き取り中）", func(ctx context.Context, report func(float64)) error {
		r, err := render.NewWith(proj, base, render.Options{Cache: st.cache, NoSounds: true})
		if err != nil {
			return err
		}
		sess, err := tr.Begin(ctx, locale)
		if err != nil {
			return err
		}
		defer sess.Close()
		start := r.Plan.Canvas.FrameTime(r.Plan.First)
		total := max(r.Plan.Canvas.FrameTime(r.Plan.First+r.Plan.Frames)-start, 0.001)
		err = r.MonoPCM(ctx, macav.SampleRate, 1, func(samples []float32, at float64) error {
			report(min(0.95, (at-start)/total))
			return sess.Feed(samples, at)
		})
		if err != nil {
			return err
		}
		words, err := sess.Finish(ctx)
		if err != nil {
			return err
		}
		report(1)
		tw := make([]editor.TranscribedWord, len(words))
		for i, w := range words {
			tw[i] = editor.TranscribedWord{Text: w.Text, Start: w.Start, End: w.End}
		}
		lines = editor.SubtitleLines(tw, editor.DefaultSegmentOptions)
		return nil
	}, func(err error) {
		if err == nil {
			err = st.St.ApplySubtitles(lines, templateID)
		}
		done(len(lines), err)
	})
}

// autoSubtitlesMenu は字幕タブの「自動生成」。言語とテンプレートを選んで作る。
// autoSubtitlesMenu は「音声から字幕を作る」のボタン（CanTranscribe のときだけ置く）。
func (st *Studio) autoSubtitlesMenu() ui.Element {
	return icons.MenuButton(icons.Captions, "音声から字幕を作る", func(m *ui.Menu) {
		for _, l := range transcribeLocales {
			m.Item("言語: " + l.Name).Checked(st.locale.Peek() == l.ID).
				OnClick(func() { st.locale.Set(l.ID) })
		}
		m.Separator()
		for _, t := range ui.Untrack(func() []model.TextTemplate { return st.St.Project.TextTemplates }) {
			m.Item("「" + t.Name + "」で作る").OnClick(func() { st.autoSubtitles(t.ID) })
		}
	}).Label("音声から字幕を作る")
}

func (st *Studio) autoSubtitles(templateID string) {
	st.GenerateSubtitles(st.locale.Peek(), templateID, func(n int, err error) {
		if err != nil {
			st.fail("字幕を作れない", err)
			return
		}
		if n > 0 {
			st.ctx.Toast(fmt.Sprintf("字幕を %d 枚置きました（新しいトラック）", n))
		}
	})
}
