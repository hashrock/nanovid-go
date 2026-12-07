package editor

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	"github.com/egoist/mygo/ui/video"

	"github.com/hashrock/nanovid-go/model"
)

var (
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true}
	audioExts = map[string]bool{".wav": true, ".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true}
	videoExts = map[string]bool{".mp4": true, ".mov": true, ".m4v": true}
)

// Importable は素材として読めそうな拡張子か。
func Importable(path string) bool {
	e := strings.ToLower(filepath.Ext(path))
	return imageExts[e] || audioExts[e] || videoExts[e]
}

// Probe はファイルを調べて素材にする（長さ・大きさ・音と映像の有無）。読むだけで何も作らない。
func Probe(path string) (model.Asset, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return model.Asset{}, err
	}
	a := model.Asset{ID: model.NewID(), Path: abs, DisplayName: strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))}
	e := strings.ToLower(filepath.Ext(abs))
	switch {
	case imageExts[e]:
		f, err := os.Open(abs)
		if err != nil {
			return a, err
		}
		defer f.Close()
		cfg, _, err := image.DecodeConfig(f)
		if err != nil {
			return a, fmt.Errorf("画像として読めない %s: %w", filepath.Base(abs), err)
		}
		a.Kind, a.HasVideo = model.AssetImage, true
		a.NaturalSize = &model.Size{W: float64(cfg.Width), H: float64(cfg.Height)}
	case audioExts[e]:
		d, err := audioDuration(abs)
		if err != nil {
			return a, fmt.Errorf("音として読めない %s: %w", filepath.Base(abs), err)
		}
		a.Kind, a.HasAudio, a.Duration = model.AssetAudio, true, d
	case videoExts[e]:
		r, err := video.NewReader(abs, video.ReaderOptions{})
		if err != nil {
			return a, fmt.Errorf("映像として読めない %s: %w", filepath.Base(abs), err)
		}
		w, h := r.Size()
		a.Duration = r.Duration().Seconds()
		r.Close()
		a.Kind, a.HasVideo = model.AssetVideo, true
		a.NaturalSize = &model.Size{W: float64(w), H: float64(h)}
		if _, err := audioDuration(abs); err == nil {
			a.HasAudio = true
		}
	default:
		return a, fmt.Errorf("読めない形式: %s", filepath.Base(abs))
	}
	return a, nil
}

func audioDuration(path string) (float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return 0, err
	}
	if c, ok := d.(interface{ Close() error }); ok {
		defer c.Close()
	}
	return float64(d.Len()) / float64(d.SampleRate()), nil
}
