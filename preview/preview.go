// Package preview はプロジェクトを再生して見る画面。
//
// 絵は書き出しと同じ Composition を render.NewPlayer で流す（縮めた解像度で、CPU で描く）。
// 音は render.Mixer で少しずつ混ぜて audio.Player で鳴らし、絵の位置に合わせ続ける。
// どちらも素材を読みながら流すだけで、中間ファイルもキャッシュも作らない。
package preview

import (
	"fmt"
	"image"
	"log"
	"math"
	"time"

	"github.com/egoist/mygo/audio"
	mrender "github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/hashrock/nanovid-go/internal/icons"
	"github.com/hashrock/nanovid-go/render"
	"github.com/hashrock/nanovid-go/timeline"
)

// Options はプレビューの作り方。
type Options struct {
	// Width は描く幅（px）。0 なら 960。キャンバスより大きければキャンバスの幅。
	Width int
	// Mute は音を鳴らさない（試験用。音の出口を開かない）。
	Mute bool
	// NoStill は止まっているときの絵を別に描かない（試験用）。ウィンドウの無い ui.Tester では
	// 別のゴルーチンからシグナルの仕組みを使えないため。
	NoStill bool
	// StillHook は止まっているときの絵ができるたびに呼ばれる（確かめる用。nil でよい）。
	StillHook func(frame int, img *image.RGBA)
}

// Preview は 1 つのプロジェクトの再生。
type Preview struct {
	R      *render.Renderer
	Player *ui.VideoPlayer
	sound  *audio.Player // Mute なら nil
	fps    float64
	// shown は止まっているときに映っているコマ。シークとコマ送りで決まる。
	// 再生中は Player.Position から求める。
	shown *ui.Signal[int]

	// still は止まっているときに上に重ねる、shown のコマの絵（stillAt のコマ）。
	//
	// MyGo のプレイヤーはシークの場でコマを組み立てるが、クリックなどの処理の中から
	// シークすると、組み立てに使うシグナルの更新がその処理の終わりまで遅れ、
	// 何も載っていないコマを描いてしまう（beta.2）。そこで止まっているときの絵は
	// 別のゴルーチンで描き（組み立ては処理の外の、画面のスレッドで行われる）、上に重ねる。
	still     *ui.Signal[*ui.Bitmap]
	stillAt   int
	stillWant int  // 次に描きたいコマ
	stillBusy bool // 描いている最中（一度に 1 枚だけ描き、終わったら最新の stillWant を描く）
	closed    bool

	// playerAt はプレイヤーを最後にシークしたコマ。-1 ならずれている。
	// プレイヤーのシークは画面のスレッドで素材を読み直す（数十〜百 ms）ので、
	// 止まっている間のシーク（スクラブ）では動かさず、絵は still に任せる。
	// 再生を始めるときに合わせる。
	playerAt int
	ctx      *ui.Context
	sources  *render.Sources // 止まっているときの絵を描く素材の映像（開いたまま）
	o        Options
}

// New は再生を用意する。止まった状態で最初のコマを映す。
func New(r *render.Renderer, o Options) (*Preview, error) {
	if o.Width == 0 {
		o.Width = 960
	}
	player, err := mrender.NewPlayer(r.PreviewComposition(o.Width))
	if err != nil {
		return nil, err
	}
	sources := render.NewSources()
	player.Pause()
	p := &Preview{R: r, Player: player, fps: float64(r.Plan.Canvas.FPS), shown: ui.NewSignal(0),
		still: ui.NewSignal[*ui.Bitmap](nil), stillAt: -1, stillWant: -1, sources: sources, o: o}
	if !o.Mute {
		p.sound = audio.NewPlayer(r.NewMixer())
	}
	return p, nil
}

// Close は再生を止め、開いている素材を閉じる。
func (p *Preview) Close() {
	p.closed = true // 描きかけの絵は捨てる
	p.sources.Close()
	p.Player.Close()
	if p.sound != nil {
		p.sound.Close()
	}
}

// Frames は出力のコマ数。
func (p *Preview) Frames() int { return p.R.Plan.Frames }

// FrameAt は再生位置をコマ番号に。
func (p *Preview) FrameAt(d time.Duration) int {
	return max(0, min(p.Frames()-1, int(math.Floor(d.Seconds()*p.fps+1e-6))))
}

func (p *Preview) timeOf(frame int) time.Duration {
	return time.Duration(float64(frame) / p.fps * float64(time.Second))
}

// Current は映っているコマ。バインディングから読むと、変わるたびに追従する。
func (p *Preview) Current() int {
	if p.Player.IsPlaying() {
		return p.FrameAt(p.Player.Position())
	}
	return p.shown.Get()
}

// Seek は frame へ飛ぶ。再生中なら続けて再生する。
func (p *Preview) Seek(frame int) {
	frame = max(0, min(p.Frames()-1, frame))
	p.shown.Set(frame)
	if p.Player.Playing() || p.o.NoStill {
		p.seekPlayer(frame)
		return
	}
	p.playerAt = -1
	p.requestStill(frame)
}

// SeekNow は Seek と同じだが、止まっていてもプレイヤーをすぐ合わせる。
// 作り直したばかりのプレビューに使う（絵が届くまで頭のコマが見えないように）。
func (p *Preview) SeekNow(frame int) {
	frame = max(0, min(p.Frames()-1, frame))
	p.shown.Set(frame)
	p.seekPlayer(frame)
	if !p.Player.Playing() {
		p.requestStill(frame)
	}
}

// seekPlayer はプレイヤー（と音）を frame へ。
func (p *Preview) seekPlayer(frame int) {
	p.Player.Seek(p.timeOf(frame))
	if p.sound != nil {
		p.sound.Seek(p.timeOf(frame))
	}
	p.playerAt = frame
}

// requestStill は止まっているときの絵を描く（別のゴルーチンで。できたら重ねる）。
// 描いている最中に頼まれたら、終わってから一番新しく頼まれたコマを描く。
func (p *Preview) requestStill(frame int) {
	if p.o.NoStill {
		return
	}
	p.stillWant = frame
	if !p.stillBusy && p.ctx != nil { // 画面に載る前なら、載ってから（Attach）描く
		p.drawStill()
	}
}

func (p *Preview) drawStill() {
	frame := p.stillWant
	if p.closed || frame < 0 || p.stillAt == frame && p.still.Peek() != nil {
		return
	}
	p.stillBusy = true
	c, comp := p.ctx, p.R.StillAt(p.o.Width, frame, p.sources)
	go func() {
		img, err := mrender.Still(comp, 0, mrender.Options{Workers: 1})
		if err != nil {
			log.Printf("プレビュー: %d コマ目を描けない: %v", frame, err)
		}
		c.Post(func() {
			p.stillBusy = false
			if p.closed {
				return
			}
			if err == nil {
				p.stillAt = frame
				p.still.Set(ui.NewBitmap(img))
				if p.o.StillHook != nil {
					p.o.StillHook(frame, img)
				}
			}
			if p.stillWant != frame && !p.Player.Playing() {
				p.drawStill()
			}
		})
	}()
}

// StillShown は、止まっていて描いた絵を重ねているか（試験用）。
func (p *Preview) StillShown() bool {
	return !p.Player.IsPlaying() && p.still.Get() != nil && p.stillAt == p.shown.Get()
}

// Step はコマ送り（n が負なら戻す）。再生中なら止める。
func (p *Preview) Step(n int) {
	cur := ui.Untrack(p.Current)
	p.Pause()
	p.Seek(cur + n)
}

// Toggle は再生と一時停止を切り替える。終わりで再生したら頭から。
func (p *Preview) Toggle() {
	if p.Player.Playing() {
		p.Pause()
		return
	}
	f := ui.Untrack(p.Current)
	if f >= p.Frames()-1 {
		f = 0
		p.shown.Set(0)
	}
	if f != p.playerAt {
		p.seekPlayer(f)
	}
	p.Player.Play()
}

// Pause は止めて、止めた所のコマを映っているコマにする。
func (p *Preview) Pause() {
	if !p.Player.Playing() {
		return
	}
	p.Player.Pause()
	f := p.FrameAt(p.Player.Position())
	p.shown.Set(f)
	p.playerAt = f
	p.requestStill(f)
}

// syncSound は音を絵に付いていかせる。再生・停止に合わせて鳴らし・止め、
// ずれが大きくなったら絵の位置へ飛ばす。
func (p *Preview) syncSound() {
	if p.sound == nil {
		return
	}
	ui.Watch(p.Player.IsPlaying, func(playing, _ bool) {
		if playing {
			p.sound.Seek(p.Player.Position())
			p.sound.Play()
		} else {
			p.sound.Pause()
		}
	})
	ui.Watch(p.Player.Position, func(pos, _ time.Duration) {
		if !p.Player.Playing() {
			return
		}
		if d := p.sound.Position() - pos; d > 120*time.Millisecond || d < -120*time.Millisecond {
			p.sound.Seek(pos)
		}
	})
}

// MARK: - 画面

var (
	muted   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	heading = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	tabular = s.FontFeatures("tnum")
)

// View は再生の画面。左に絵、右にこのコマのレイヤー、下に再生の操作。
func (p *Preview) View() {
	p.Attach()
	p.Shortcuts()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(s.Hex("#000000"))).Children(p.VideoView)
			p.sidebar()
		})
		p.Transport()
	})
}

// Attach は音を絵に付いていかせ、止まっているときの絵を描き始める。
// 画面に載せるとき一度呼ぶ（外れると止まる）。
func (p *Preview) Attach() {
	p.ctx = ui.Current()
	p.syncSound()
	if !p.Player.Playing() {
		p.requestStill(p.shown.Peek())
	}
}

// Shortcuts は再生のキー操作（Space、← →、Shift+← →、Home / End）。
func (p *Preview) Shortcuts() {
	ui.Shortcut(0, ui.KeySpace, p.Toggle)
	ui.Shortcut(0, ui.KeyLeft, func() { p.Step(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { p.Step(1) })
	ui.Shortcut(ui.Shift, ui.KeyLeft, func() { p.Step(-int(p.fps)) })
	ui.Shortcut(ui.Shift, ui.KeyRight, func() { p.Step(int(p.fps)) })
	ui.Shortcut(0, ui.KeyHome, func() { p.Pause(); p.Seek(0) })
	ui.Shortcut(0, ui.KeyEnd, func() { p.Pause(); p.Seek(p.Frames() - 1) })
}

// VideoView は絵だけ（黒地に縦横比を保って収める）。
func (p *Preview) VideoView() {
	ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Padding(12)).Children(func() {
		v := ui.Video(p.Player).Fit(ui.Contain).Label("プレビュー").Style(s.Width(s.Fill), s.Height(s.Fill))
		v.DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if bm := p.still.Peek(); bm != nil && !p.Player.Playing() && (p.stillAt == p.shown.Peek() || p.playerAt != p.shown.Peek()) {
				pt.Image(bm, r, ui.Contain)
			}
		})
		ui.Effect(func() {
			p.StillShown()
			v.Repaint()
		})
	})
}

// LiveTime は再生中なら、いま映している位置のタイムライン上の時刻（秒）を、コマに丸めずに返す。
// バインディングの Position は 0.25 秒刻みでしか知らせないので、毎フレーム描くものはこれを読む。
// 追従はしない（読む側が Painter.AnimationFrame で次のフレームを頼む）。
func (p *Preview) LiveTime() (float64, bool) {
	t := ui.Untrack(func() float64 {
		if !p.Player.IsPlaying() {
			return -1
		}
		c := p.R.Plan.Canvas
		start := c.FrameTime(p.R.Plan.First)
		end := c.FrameTime(p.R.Plan.First + p.Frames())
		return min(start+p.Player.Position().Seconds(), end)
	})
	return t, t >= 0
}

// TimelineTime はコマのタイムライン上の時刻（秒）。
func (p *Preview) TimelineTime(frame int) float64 {
	return p.R.Plan.Canvas.FrameTime(p.R.Plan.First + frame)
}

// FrameOf はタイムライン上の時刻のコマ（出力の範囲に収める）。
func (p *Preview) FrameOf(sec float64) int {
	return max(0, min(p.Frames()-1, p.R.Plan.Canvas.FrameIndex(sec)-p.R.Plan.First))
}

func (p *Preview) sidebar() {
	ui.Column().Style(s.Width(260), s.Height(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		c := p.R.Plan.Canvas
		ui.Text(p.R.Plan.Project.Name).Style(s.FontWeight(s.Semibold))
		ui.Textf("%d×%d・%dfps・%d コマ", c.Width, c.Height, c.FPS, p.Frames()).Style(muted)

		ui.Text("このコマのレイヤー").Style(heading, s.MarginTop(8))
		ui.Dynamic(func() {
			layers := p.R.Describe(p.Current())
			if len(layers) == 0 {
				ui.Text("（背景だけ）").Style(muted)
			}
			// 前面を上に並べる。
			for i := len(layers) - 1; i >= 0; i-- {
				l := layers[i]
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(kindLabel(string(l.Kind))).Style(muted, s.Width(36))
					ui.Text(l.Name).Style(s.Grow(1))
					if l.Skipped != "" {
						ui.Text("描けない").Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					} else if l.Alpha < 0.999 {
						ui.Textf("%.0f%%", l.Alpha*100).Style(muted, tabular)
					}
				})
			}
		})

		skipped := append(append([]string{}, names(p.R.Plan.Skipped)...), names(p.R.Problems)...)
		if len(skipped) > 0 {
			ui.Text("描かない・鳴らさないクリップ").Style(heading, s.MarginTop(8))
			for _, n := range skipped {
				ui.Text(n).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
		}
	})
}

// Transport は再生の操作の列（ボタン・スライダ・位置）。
func (p *Preview) Transport() {
	pos := ui.NewSignal(0.0)
	// スライダは映っているコマに付いていき、動かされたらそこへ飛ぶ。
	ui.Watch(func() float64 { return float64(p.Current()) }, func(v, _ float64) { pos.Set(v) })
	ui.Watch(pos.Get, func(v, _ float64) {
		if f := int(math.Round(v)); f != ui.Untrack(p.Current) {
			p.Seek(f)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
		icons.IconButton(icons.SkipBack, "先頭へ").Tooltip("先頭へ（Home）").OnClick(func() { p.Pause(); p.Seek(0) })
		icons.IconButton(icons.StepBack, "前のコマ").Tooltip("前のコマ（←）").OnClick(func() { p.Step(-1) })
		playLabel := func() string {
			if p.Player.IsPlaying() {
				return "一時停止"
			}
			return "再生"
		}
		ui.PrimaryButton("").Label(playLabel).Tooltip("再生・一時停止（Space）").Style(s.Width(96)).OnClick(p.Toggle).Children(func() {
			ui.Icon(func() *ui.SVG {
				if p.Player.IsPlaying() {
					return icons.Pause
				}
				return icons.Play
			}).Style(s.Width(15), s.Height(15))
			ui.Text(playLabel).Style(s.NoWrap(true))
		})
		icons.IconButton(icons.StepForward, "次のコマ").Tooltip("次のコマ（→）").OnClick(func() { p.Step(1) })
		icons.IconButton(icons.SkipForward, "末尾へ").Tooltip("末尾へ（End）").OnClick(func() { p.Pause(); p.Seek(p.Frames() - 1) })
		ui.Slider(pos, 0, float64(max(1, p.Frames()-1))).Label("再生位置").Style(s.Grow(1))
		ui.Text(func() string {
			f := p.Current()
			return fmt.Sprintf("%s / %s　コマ %d", clock(float64(f)/p.fps), clock(float64(p.Frames())/p.fps), f)
		}).Label("位置").Style(tabular, s.Width(190))
	})
}

// clock は秒を「分:秒.百分の一」に。
func clock(sec float64) string {
	cs := int(math.Round(sec * 100))
	return fmt.Sprintf("%02d:%02d.%02d", cs/6000, cs/100%60, cs%100)
}

func kindLabel(k string) string {
	switch k {
	case "video":
		return "映像"
	case "image":
		return "画像"
	case "text":
		return "文字"
	}
	return k
}

func names(list []timeline.Skipped) []string {
	var out []string
	for _, v := range list {
		out = append(out, fmt.Sprintf("%s（%s）", v.Name, v.Reason))
	}
	return out
}
