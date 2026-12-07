// Package sample は検査用のプロジェクトと素材を作る。素材の映像と音は ffmpeg で作る。
package sample

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/hashrock/nanovid-go/model"
)

// Make は検査用のプロジェクトを作る。素材はパッケージの隣の media/ に置き、
// 相対パスで参照する（Swift 版と同じく、書類のあるフォルダが起点）。
//
// 映像・画像・テキスト（4 種のテンプレート）・音、フェード・移動・拡大・回転・
// 不透明度・書き出す範囲の外にはみ出すクリップを一通り含む。
func Make(path string) error {
	pkg, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	base := filepath.Dir(pkg)
	media := filepath.Join(base, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		return err
	}

	ffmpeg := func(args ...string) error {
		cmd := exec.Command("ffmpeg", append([]string{"-loglevel", "error", "-y"}, args...)...)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("ffmpeg %v: %w", args, err)
		}
		return nil
	}
	// 横長の映像（音つき）。コマ番号と時刻が焼き込まれるので、どのコマを描いたか絵で分かる。
	if err := ffmpeg("-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=8",
		"-f", "lavfi", "-i", "sine=frequency=330:duration=8",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-g", "30", "-c:a", "aac", "-shortest", filepath.Join(media, "landscape.mp4")); err != nil {
		return err
	}
	// 縦長の映像（音なし）。キャンバスに収める（左右に余白）配置を見る。
	if err := ffmpeg("-f", "lavfi", "-i", "testsrc2=size=720x1280:rate=30:duration=4",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", filepath.Join(media, "portrait.mp4")); err != nil {
		return err
	}
	// 画像（透明つき）。
	if err := writePNG(filepath.Join(media, "badge.png"), badge(400, 400)); err != nil {
		return err
	}
	// BGM（WAV）。
	if err := ffmpeg("-f", "lavfi", "-i", "sine=frequency=523:duration=10", filepath.Join(media, "tone.wav")); err != nil {
		return err
	}

	p := model.Starter()
	p.Name = "sample"
	sz := func(w, h float64) *model.Size { return &model.Size{W: w, H: h} }
	land := model.Asset{ID: model.NewID(), Path: "media/landscape.mp4", DisplayName: "landscape.mp4", Kind: model.AssetVideo, Duration: 8, NaturalSize: sz(1280, 720), HasAudio: true, HasVideo: true}
	port := model.Asset{ID: model.NewID(), Path: "media/portrait.mp4", DisplayName: "portrait.mp4", Kind: model.AssetVideo, Duration: 4, NaturalSize: sz(720, 1280), HasVideo: true}
	img := model.Asset{ID: model.NewID(), Path: "media/badge.png", DisplayName: "badge.png", Kind: model.AssetImage, NaturalSize: sz(400, 400)}
	tone := model.Asset{ID: model.NewID(), Path: "media/tone.wav", DisplayName: "tone.wav", Kind: model.AssetAudio, Duration: 10, HasAudio: true}
	missing := model.Asset{ID: model.NewID(), Path: "media/missing.mp4", DisplayName: "missing.mp4", Kind: model.AssetVideo, Duration: 4, HasVideo: true}
	p.Assets = []model.Asset{land, port, img, tone, missing}

	clip := func(name string, start, dur float64, c model.ClipContent) model.Clip {
		return model.Clip{ID: model.NewID(), Name: name, Start: start, Duration: dur, Content: c, Transform: model.Identity, Opacity: 1, Volume: 1}
	}
	mediaOf := func(a model.Asset, src float64) model.ClipContent {
		return model.ClipContent{Media: &model.MediaRef{AssetID: a.ID, SourceStart: src}}
	}
	textOf := func(t model.TextTemplate, props map[string]model.PropValue) model.ClipContent {
		return model.ClipContent{Text: &model.TextInstance{TemplateID: t.ID, Props: props}}
	}
	str := model.StringValue
	tm := p.TextTemplates // 字幕, シンプル字幕, 左下, タイトル

	// 映像 1: 横長（素材の 1 秒目から、頭 0.5 秒でフェードイン）→ 縦長。
	a := clip("横長", 0, 4, mediaOf(land, 1))
	a.Fade = model.Fade{In: 0.5}
	b := clip("縦長", 4, 2, mediaOf(port, 0))
	b.Fade = model.Fade{Out: 0.5}
	p.Tracks[0].Clips = []model.Clip{a, b}

	// テロップ: 4 種のテンプレート。
	t1 := clip("字幕", 0.5, 1.5, textOf(tm[0], map[string]model.PropValue{"text": str("こんにちは、nanovid-go です")}))
	t2 := clip("シンプル字幕", 2, 1.5, textOf(tm[1], map[string]model.PropValue{
		"text": str("長い字幕は枠の幅で折り返す。縁取りと影がついて、背景がどんな色でも読める。")}))
	t3 := clip("左下", 3.5, 1.5, textOf(tm[2], nil))
	t4 := clip("タイトル", 5, 1, textOf(tm[3], map[string]model.PropValue{"title": str("nanovid-go"), "subtitle": str("renderer on MyGo")}))
	t4.Transform = model.Transform{Scale: 0.8, Position: model.Point{X: 0.05, Y: 0}}
	t4.Fade = model.Fade{In: 0.3}
	p.Tracks[1].Clips = []model.Clip{t1, t2, t3, t4}

	// 重ね: 画像を右上に小さく回して半透明で。終わりでフェードアウト。
	pip := clip("バッジ", 1, 4, mediaOf(img, 0))
	pip.Transform = model.Transform{Scale: 0.3, Position: model.Point{X: 0.3, Y: -0.25}, Rotation: 0.3}
	pip.Opacity = 0.85
	pip.Fade = model.Fade{Out: 1}
	// 小窓: 横長映像を左上に。素材の 5 秒目から。
	win := clip("小窓", 2, 2, mediaOf(land, 5))
	win.Transform = model.Transform{Scale: 0.35, Position: model.Point{X: -0.3, Y: -0.3}}
	broken := clip("読めない素材", 5, 1, mediaOf(missing, 0))
	overlay := model.Track{ID: model.NewID(), Name: "重ね", Kind: model.TrackVideo, Clips: []model.Clip{pip, win, broken}}

	// 音声: BGM を 0.5 の音量で、頭と終わり 1 秒ずつフェード。
	bgm := clip("BGM", 0, 6, mediaOf(tone, 0))
	bgm.Volume = 0.5
	bgm.Fade = model.Fade{In: 1, Out: 1}
	p.Tracks[2].Clips = []model.Clip{bgm}

	// 重なり順: 映像 1 → 重ね → テロップ → 音声。
	p.Tracks = []model.Track{p.Tracks[0], overlay, p.Tracks[1], p.Tracks[2]}

	if err := model.Save(p, pkg); err != nil {
		return err
	}
	return nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	if err := png.Encode(w, img); err != nil {
		f.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// badge は透明の地に、縁のある丸と三角。
func badge(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cx, cy, rad := float64(w)/2, float64(h)/2, float64(min(w, h))/2-4
	for y := range h {
		for x := range w {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			switch {
			case d < rad-24:
				img.Set(x, y, color.RGBA{255, 200, 40, 255})
				// 右向きの三角（再生ボタン）
				fx, fy := (float64(x)-cx)/rad, (float64(y)-cy)/rad
				if fx > -0.3 && fx < 0.45 && math.Abs(fy) < (0.45-fx)*0.75 {
					img.Set(x, y, color.RGBA{30, 30, 30, 255})
				}
			case d < rad:
				img.Set(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	return img
}
