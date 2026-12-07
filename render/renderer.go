// Package render は計画（timeline.Plan）を MyGo の render プラグインで絵と音にする。
//
// 1 コマは ui のビューで、クリップ 1 本が 1 レイヤーになる。書き出し・1 コマの
// 描画（検査）・プレビューのどれも同じ Composition を通るので、見た目が食い違わない。
package render

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"math"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	mrender "github.com/egoist/mygo/plugins/render"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"github.com/hashrock/nanovid-go/model"
	"github.com/hashrock/nanovid-go/timeline"
)

// Renderer は 1 つのプロジェクトを描く。素材は New で確かめて読み込んでおく。
type Renderer struct {
	Plan *timeline.Plan
	base string

	// 素材 ID ごとの、描くのに要るもの。View は複数のワーカーから同時に走るので、
	// ここは New のあとは読むだけにする。
	videos map[string]videoInfo
	images map[string]*ui.Bitmap
	// sounds は音のクリップ ID ごとの、書き出す範囲で鳴る部分だけを展開した音。
	sounds map[string]*mrender.Sound
	texts  map[string]*textLayer // クリップ ID ごと

	// Problems は描けない・鳴らせない素材とその理由。描くときは飛ばす。
	Problems []timeline.Skipped

	o Options
}

// Options はレンダラの作り方。
type Options struct {
	// Cache は素材の調べた結果（映像の大きさ・画像）を、作り直しをまたいで使い回す。
	// 編集のたびにプレビューを作り直すので、毎回ファイルを開き直さずに済む。nil なら使い回さない。
	Cache *Cache
	// NoSounds は音を展開しない（読めるかだけ確かめる）。プレビューは Mixer で鳴らすので要らない。
	// これで作ったレンダラの Composition は音を持たない。
	NoSounds bool
}

// Cache は素材のパスごとの、調べた結果。ゴルーチンをまたいで使える。
// 画像は展開したものを持つ（描くのに要る）。映像と音は大きさと読めるかだけで、中身は持たない。
type Cache struct {
	mu     sync.Mutex
	videos map[string]videoInfo
	images map[string]*ui.Bitmap
	sounds map[string]bool
}

// NewCache は空のキャッシュ。
func NewCache() *Cache {
	return &Cache{videos: map[string]videoInfo{}, images: map[string]*ui.Bitmap{}, sounds: map[string]bool{}}
}

// Forget は path の結果を捨てる（ファイルが差し替わったとき）。
func (c *Cache) Forget(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.videos, path)
	delete(c.images, path)
	delete(c.sounds, path)
}

type videoInfo struct {
	path string
	w, h int
}

// New は計画を立て、素材を開いて確かめる。開けない素材のクリップは Problems に入れて飛ばす。
func New(p model.Project, base string) (*Renderer, error) {
	return NewWith(p, base, Options{})
}

// NewWith は Options を指定して作る。
func NewWith(p model.Project, base string, o Options) (*Renderer, error) {
	pl := timeline.Build(p)
	if pl.Frames == 0 {
		return nil, errors.New("書き出す範囲が空（クリップが無いか、範囲が 1 コマに満たない）")
	}
	r := &Renderer{
		Plan:   pl,
		base:   base,
		videos: map[string]videoInfo{},
		images: map[string]*ui.Bitmap{},
		sounds: map[string]*mrender.Sound{},
		texts:  map[string]*textLayer{},
		o:      o,
	}
	bad := map[string]string{}
	problem := func(c model.Clip, reason string) {
		r.Problems = append(r.Problems, timeline.Skipped{ClipID: c.ID, Name: c.Name, Reason: reason})
	}
	canvas := pl.Canvas.Size()

	for _, l := range pl.Layers {
		switch l.Kind {
		case timeline.KindVideo:
			if err := r.openVideo(l.Asset, bad); err != nil {
				problem(l.Clip, err.Error())
			}
		case timeline.KindImage:
			if err := r.openImage(l.Asset, bad); err != nil {
				problem(l.Clip, err.Error())
			}
		case timeline.KindText:
			t := newTextLayer(*l.Template, l.Clip.Content.Text.ResolvedProps(*l.Template), canvas)
			if t == nil {
				problem(l.Clip, "描くものが無い（文字が空か、ノードが全部非表示）")
				continue
			}
			r.texts[l.Clip.ID] = t
		}
	}
	for _, snd := range pl.Sounds {
		if err := r.openSound(snd, bad); err != nil {
			problem(snd.Clip, err.Error())
		}
	}
	return r, nil
}

func (r *Renderer) openVideo(a *model.Asset, bad map[string]string) error {
	if _, ok := r.videos[a.ID]; ok {
		return nil
	}
	if why, ok := bad["v"+a.ID]; ok {
		return errors.New(why)
	}
	path := a.Resolve(r.base)
	if c := r.o.Cache; c != nil {
		c.mu.Lock()
		v, ok := c.videos[path]
		c.mu.Unlock()
		if ok {
			r.videos[a.ID] = v
			return nil
		}
	}
	rd, err := video.NewReader(path, video.ReaderOptions{})
	if err != nil {
		bad["v"+a.ID] = unreadable("映像", a, r.base, err)
		return errors.New(bad["v"+a.ID])
	}
	w, h := rd.Size()
	rd.Close()
	v := videoInfo{path: path, w: w, h: h}
	r.videos[a.ID] = v
	if c := r.o.Cache; c != nil {
		c.mu.Lock()
		c.videos[path] = v
		c.mu.Unlock()
	}
	return nil
}

func (r *Renderer) openImage(a *model.Asset, bad map[string]string) error {
	if _, ok := r.images[a.ID]; ok {
		return nil
	}
	if why, ok := bad["i"+a.ID]; ok {
		return errors.New(why)
	}
	path := a.Resolve(r.base)
	if c := r.o.Cache; c != nil {
		c.mu.Lock()
		b, ok := c.images[path]
		c.mu.Unlock()
		if ok {
			r.images[a.ID] = b
			return nil
		}
	}
	f, err := os.Open(path)
	if err == nil {
		var img image.Image
		img, _, err = image.Decode(f)
		f.Close()
		if err == nil {
			b := ui.NewBitmap(img)
			r.images[a.ID] = b
			if c := r.o.Cache; c != nil {
				c.mu.Lock()
				c.images[path] = b
				c.mu.Unlock()
			}
			return nil
		}
	}
	bad["i"+a.ID] = unreadable("画像", a, r.base, err)
	return errors.New(bad["i"+a.ID])
}

// openSound は音のクリップのうち、書き出す範囲で鳴る部分だけを読んで展開する。
//
// render.OpenSound は素材を丸ごと 48kHz ステレオの float に展開するので、
// 1 時間の収録を 6 秒使うだけでも 1.4GB 要る。ここでは素材のデコーダを
// 鳴り始めまで飛ばし、鳴る長さで止めてから render.NewSound に渡す。
// 展開するのはクリップが鳴る長さぶんだけになる（同じ素材を何本置いても、そのぶんずつ）。
func (r *Renderer) openSound(snd timeline.Sound, bad map[string]string) error {
	a := snd.Asset
	if why, ok := bad["s"+a.ID]; ok {
		return errors.New(why)
	}
	pl := r.Plan
	from := max(0, snd.Start-pl.First)
	to := min(pl.Frames, snd.End-pl.First)
	if to <= from {
		return nil // 書き出す範囲で鳴らない
	}
	// 頭が範囲の前から始まるクリップは、そのぶん素材の先から鳴らす。
	start := snd.Clip.Content.Media.SourceStart + pl.Canvas.FrameTime(pl.First+from-snd.Start)
	length := pl.Canvas.FrameTime(to - from)

	if r.o.NoSounds {
		path := a.Resolve(r.base)
		if c := r.o.Cache; c != nil {
			c.mu.Lock()
			ok := c.sounds[path]
			c.mu.Unlock()
			if ok {
				return nil
			}
		}
		if err := checkSound(path); err != nil {
			bad["s"+a.ID] = unreadable("音", a, r.base, err)
			return errors.New(bad["s"+a.ID])
		}
		if c := r.o.Cache; c != nil {
			c.mu.Lock()
			c.sounds[path] = true
			c.mu.Unlock()
		}
		return nil
	}
	sound, err := openSoundRange(a.Resolve(r.base), start, length)
	if err != nil {
		bad["s"+a.ID] = unreadable("音", a, r.base, err)
		return errors.New(bad["s"+a.ID])
	}
	r.sounds[snd.Clip.ID] = sound
	return nil
}

// checkSound は path の音が読めるかだけを確かめる（展開しない）。
func checkSound(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return err
	}
	if c, ok := d.(io.Closer); ok {
		c.Close()
	}
	return nil
}

// openSoundRange は path の音の start 秒から length 秒ぶんだけを展開する。
func openSoundRange(path string, start, length float64) (*mrender.Sound, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return nil, err
	}
	rate := float64(d.SampleRate())
	first := int64(start*rate + 0.5)
	frames := int64(length*rate + 0.5)
	if n := d.Len(); n >= 0 {
		frames = max(0, min(frames, n-first))
	}
	if frames == 0 {
		// 素材が鳴り始めより短い。無音にしておく。
		return mrender.SoundOf(d.SampleRate(), 1, make([]float32, 1)), nil
	}
	w := &window{d: d, first: first, total: frames}
	if err := w.SetPosition(0); err != nil {
		return nil, fmt.Errorf("%.3f 秒へ飛べない: %w", start, err)
	}
	return mrender.NewSound(w)
}

// window はデコーダの [first, first+total) フレームだけを見せる。
type window struct {
	d            audio.Decoder
	first, total int64
	left         int64
}

func (w *window) SampleRate() int { return w.d.SampleRate() }
func (w *window) Channels() int   { return w.d.Channels() }
func (w *window) Len() int64      { return w.total }

func (w *window) SetPosition(frame int64) error {
	frame = max(0, min(frame, w.total))
	if err := w.d.SetPosition(w.first + frame); err != nil {
		return err
	}
	w.left = w.total - frame
	return nil
}

func (w *window) Read(buf []float32) (int, error) {
	if w.left <= 0 {
		return 0, io.EOF
	}
	ch := w.d.Channels()
	if limit := w.left * int64(ch); int64(len(buf)) > limit {
		buf = buf[:limit]
	}
	n, err := w.d.Read(buf)
	w.left -= int64(n / ch)
	if err == io.EOF && n > 0 {
		err = nil // 次の Read で EOF を返す
		if w.left > 0 {
			w.left = 0 // 素材が Len より短かった
		}
	}
	return n, err
}

// unreadable は素材が読めない理由。ファイルが無いときはそれだけを短く言う
// （画面に出すので、OS のエラーのパスまでは要らない）。
func unreadable(what string, a *model.Asset, base string, err error) string {
	if _, serr := os.Stat(a.Resolve(base)); errors.Is(serr, fs.ErrNotExist) {
		return fmt.Sprintf("素材のファイルが無い: %s", a.Path)
	}
	return fmt.Sprintf("%sが読めない %s: %v", what, a.DisplayName, err)
}

// MARK: - Composition

// Composition は計画を MyGo の Composition にしたもの。書き出しと検査はこれを使う。
// Scale は 1 で、ビューの 1 DIP がキャンバスの 1 px になる。
func (r *Renderer) Composition() mrender.Composition { return r.composition(1, nil) }

// PreviewComposition はプレビュー用の、幅を width px に縮めた Composition。
// 組み立ては書き出しと同じで、Scale（1 DIP が何 px か）で縮めるだけなので、置き場所は変わらない。
// 素材の映像も縮めて読む（デコーダが縮められるところでは縮めながら読む）。
// width がキャンバスの幅以上なら Composition と同じ。
func (r *Renderer) PreviewComposition(width int) mrender.Composition {
	return r.composition(r.previewScale(width), nil)
}

// StillAt は PreviewComposition の frame コマ目だけを 1 コマにした Composition
// （mrender.Still(c, 0, …) で描く）。飛び飛びのコマを 1 枚ずつ描くときに使う。
//
// mrender.Still は描くコマの前のコマをすべて組み立てる（ui のアニメーションのため）ので、
// そのまま後ろのコマを描くと、頭からそこまでの素材の映像まで読んでしまう。
// nanovid の絵はコマ番号だけで決まるので、前のコマは要らない。
//
// 素材の映像は src で開いたままにし、描くたびに開き直さない（近いコマなら続きを読むだけ）。
// src は使い終わったら Close する。
func (r *Renderer) StillAt(width, frame int, src *Sources) mrender.Composition {
	scale := r.previewScale(width)
	c := r.composition(scale, src)
	c.Frames = 1
	c.View = func(f mrender.Frame) { r.view(f.Shift(-frame, 0), scale, src) }
	return c
}

func (r *Renderer) previewScale(width int) float64 {
	if width <= 0 || width >= r.Plan.Canvas.Width {
		return 1
	}
	return float64(width) / float64(r.Plan.Canvas.Width)
}

func (r *Renderer) composition(scale float64, src *Sources) mrender.Composition {
	c := r.Plan.Canvas
	return mrender.Composition{
		Width:      int(math.Round(float64(c.Width) * scale)),
		Height:     int(math.Round(float64(c.Height) * scale)),
		FPS:        float64(c.FPS),
		Frames:     r.Plan.Frames,
		Scale:      float32(scale),
		Background: color(c.BackgroundColor, 1),
		View:       func(f mrender.Frame) { r.view(f, scale, src) },
	}
}

func (r *Renderer) view(f mrender.Frame, scale float64, src *Sources) {
	pl := r.Plan
	for _, l := range pl.Layers {
		from := max(0, l.Start-pl.First)
		to := min(pl.Frames, l.End-pl.First)
		if to <= from {
			continue
		}
		l := l
		switch l.Kind {
		case timeline.KindVideo:
			if v, ok := r.videos[l.Asset.ID]; ok {
				f.Sequence(from, to-from, func(mrender.Frame) { r.videoLayer(f, l, v, scale, src) })
			}
		case timeline.KindImage:
			if b, ok := r.images[l.Asset.ID]; ok {
				f.Sequence(from, to-from, func(mrender.Frame) { r.imageLayer(f, l, b) })
			}
		case timeline.KindText:
			if t, ok := r.texts[l.Clip.ID]; ok {
				f.Sequence(from, to-from, func(mrender.Frame) { r.textLayer(f, l, t) })
			}
		}
	}
	for _, snd := range pl.Sounds {
		from := max(0, snd.Start-pl.First)
		to := min(pl.Frames, snd.End-pl.First)
		sound, ok := r.sounds[snd.Clip.ID]
		if to <= from || !ok {
			continue
		}
		snd := snd
		f.Sequence(from, to-from, func(g mrender.Frame) {
			// sound は鳴り始めから切り出してあるので、頭から鳴らす。
			g.Audio(sound, mrender.AudioOptions{
				VolumeFunc: func() float64 {
					t := pl.Canvas.FrameTime(pl.First) + f.Exact()/float64(pl.Canvas.FPS)
					return snd.Clip.EffectiveVolume(t)
				},
			})
		})
	}
}

// opacity はレイヤーの不透明度を、コマに合わせて変える style。
func (r *Renderer) opacity(f mrender.Frame, l timeline.Layer) s.Attr {
	return s.Opacity(func() float32 { return float32(r.Plan.Alpha(l, f.Index())) })
}

// mediaMatrix は映像・画像を回す変換。矩形の中心まわりに回す。
//
// Swift 版は Core Image（y が上向き）で回すので、正の角度は画面で反時計回り。
// MyGo の Rotation は画面（y が下向き）で時計回りなので、符号を反転する。
func mediaMatrix(rect model.Rect, rotation float64) (ui.Matrix, bool) {
	if rotation == 0 {
		return ui.Matrix{}, false
	}
	return ui.Rotation(float32(-rotation*180/math.Pi)).Around(float32(rect.MidX()), float32(rect.MidY())), true
}

func (r *Renderer) imageLayer(f mrender.Frame, l timeline.Layer, b *ui.Bitmap) {
	w, h := b.Size()
	rect := model.MediaRect(model.Size{W: float64(w), H: float64(h)}, l.Clip.Transform, r.Plan.Canvas.Size())
	mrender.Layer().Style(r.opacity(f, l)).Draw(func(p *ui.Painter, _ ui.Rect) {
		draw := func() { p.Image(b, uiRect(rect), ui.FillBox) }
		if m, ok := mediaMatrix(rect, l.Clip.Transform.Rotation); ok {
			p.Transform(m, draw)
		} else {
			draw()
		}
	})
}

// videoLayer は映像のレイヤー。コマが進むたびに描き直させ、描くとき（Draw）に
// 素材のコマを読む。
//
// 読むのを Draw でするのは、Draw がワーカー（プレビューではプレイヤー）の
// ゴルーチンで走り、メインスレッドを塞がないから。また render.Video は音を混ぜる
// ためにコマを一度描かずに進めるが、そのとき映像を読まずに済む。
func (r *Renderer) videoLayer(f mrender.Frame, l timeline.Layer, v videoInfo, scale float64, pool *Sources) {
	rect := model.MediaRect(model.Size{W: float64(v.w), H: float64(v.h)}, l.Clip.Transform, r.Plan.Canvas.Size())
	var opts video.ReaderOptions
	if scale < 1 {
		// 置く矩形の幅（キャンバスでの px に縮めた分）より細かくは要らない。
		opts.MaxWidth = max(16, int(math.Ceil(rect.W*scale)))
	}
	var src *videoSource
	if pool != nil {
		src = pool.get(fmt.Sprintf("%s|%d", l.Clip.ID, opts.MaxWidth), v, opts)
	} else {
		src = &videoSource{path: v.path, w: v.w, h: v.h, opts: opts}
		ui.OnCleanup(src.close)
	}

	var el ui.Element
	mrender.Layer().Ref(&el).Style(r.opacity(f, l)).Draw(func(p *ui.Painter, _ ui.Rect) {
		bm := src.at(r.Plan.SourceTime(l, f.Index()))
		if bm == nil {
			return
		}
		draw := func() { p.Image(bm, uiRect(rect), ui.FillBox) }
		if m, ok := mediaMatrix(rect, l.Clip.Transform.Rotation); ok {
			p.Transform(m, draw)
		} else {
			draw()
		}
	})
	ui.Watch(f.Index, func(int, int) { el.Repaint() })
}

// videoSource は 1 レイヤーぶんの映像の読み手。開くのは最初に描くとき。
type videoSource struct {
	path string
	w, h int
	opts video.ReaderOptions

	mu     sync.Mutex
	reader *video.Reader
	bitmap *ui.Bitmap
	err    error
	last   time.Duration // bitmap に入っているコマの始まり
	has    bool
	closed bool
}

// Sources は StillComposition で描くあいだ開いたままにする映像の読み手。
// クリップ（と読む大きさ）ごとに 1 つ。持つのはデコーダと 1 コマぶんの絵だけ。
type Sources struct {
	mu     sync.Mutex
	m      map[string]*videoSource
	closed bool
}

// NewSources は空の Sources。
func NewSources() *Sources { return &Sources{m: map[string]*videoSource{}} }

func (s *Sources) get(key string, v videoInfo, opts video.ReaderOptions) *videoSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.m[key]
	if src == nil {
		src = &videoSource{path: v.path, w: v.w, h: v.h, opts: opts, closed: s.closed}
		s.m[key] = src
	}
	return src
}

// Close は開いている読み手をすべて閉じる。描いている最中でもよい（それ以降は何も映さない）。
func (s *Sources) Close() {
	s.mu.Lock()
	s.closed = true
	list := s.m
	s.m = map[string]*videoSource{}
	s.mu.Unlock()
	for _, src := range list {
		src.close()
	}
}

// at は素材の時刻 t（秒）に映っているコマ。読めなければ nil。
func (v *videoSource) at(t float64) *ui.Bitmap {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err != nil || v.closed {
		return nil
	}
	if v.reader == nil {
		v.reader, v.err = video.NewReader(v.path, v.opts)
		if v.err != nil {
			return nil
		}
		v.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, v.w, v.h)))
	}
	// コマ境界ちょうどの時刻が浮動小数の誤差で前のコマに落ちないよう、
	// 1 コマよりずっと短いぶんだけ先を読む。
	img, start, err := v.reader.Frame(seconds(t) + 250*time.Microsecond)
	if err != nil {
		if v.has {
			return v.bitmap // 末尾を越えたら最後のコマのまま
		}
		v.err = err
		return nil
	}
	if !v.has || start != v.last {
		v.bitmap.UpdateYUV(img)
		v.last, v.has = start, true
	}
	return v.bitmap
}

func (v *videoSource) close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closed = true
	if v.reader != nil {
		v.reader.Close()
		v.reader = nil
	}
}

func (r *Renderer) textLayer(f mrender.Frame, l timeline.Layer, t *textLayer) {
	canvas := r.Plan.Canvas.Size()
	m := overlayMatrix(l.Clip.Transform, canvas)
	mrender.Layer().Style(r.opacity(f, l)).Draw(func(p *ui.Painter, _ ui.Rect) {
		p.Transform(m, func() { t.paint(p) })
	})
}

// overlayMatrix はテキストを置く変換。キャンバスの中心まわりに拡大・回転し、位置をずらす
// （model.OverlayRect と同じ式）。回転の向きは mediaMatrix と同じく反転する。
func overlayMatrix(t model.Transform, canvas model.Size) ui.Matrix {
	cx, cy := float32(canvas.W/2), float32(canvas.H/2)
	return ui.Translation(-cx, -cy).
		Then(ui.Scaling(float32(t.Scale), float32(t.Scale))).
		Then(ui.Rotation(float32(-t.Rotation * 180 / math.Pi))).
		Then(ui.Translation(cx+float32(t.Position.X*canvas.W), cy+float32(t.Position.Y*canvas.H)))
}

// MARK: - 出力

// Still は出力の i コマ目の絵（前のコマは組み立てない）。
func (r *Renderer) Still(i int, o mrender.Options) (*image.RGBA, error) {
	src := NewSources()
	defer src.Close()
	return mrender.Still(r.StillAt(r.Plan.Canvas.Width, i, src), 0, o)
}

// Video は動画ファイルに書き出す。
func (r *Renderer) Video(ctx context.Context, path string, o mrender.Options) error {
	return mrender.Video(ctx, r.Composition(), path, o)
}

// MARK: - 小物

func seconds(t float64) time.Duration { return time.Duration(t * float64(time.Second)) }

func uiRect(r model.Rect) ui.Rect {
	return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
}

// color は model の色を MyGo の色に。alpha は掛ける不透明度。
func color(c model.Color, alpha float64) s.Color {
	b := func(v float64) uint8 { return uint8(max(0, min(255, v*255+0.5))) }
	return s.RGBA(b(c.R), b(c.G), b(c.B), float32(max(0, min(1, c.A*alpha))))
}
