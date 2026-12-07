package render

import (
	"image"

	"github.com/egoist/mygo/ui"
)

// YUVToRGBA は読んだ映像のコマを RGBA にする。検査で書き出した動画と描いた絵を比べるのに使う。
func YUVToRGBA(img *ui.YUVImage) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, img.Width, img.Height))
	// 係数（Kr, Kb）。
	kr, kb := 0.299, 0.114
	switch img.Matrix {
	case ui.BT709:
		kr, kb = 0.2126, 0.0722
	case ui.BT2020:
		kr, kb = 0.2627, 0.0593
	}
	kg := 1 - kr - kb
	clamp := func(v float64) uint8 { return uint8(max(0, min(255, v+0.5))) }
	for y := range img.Height {
		for x := range img.Width {
			yy := float64(img.Planes[0][y*img.Strides[0]+x])
			var cb, cr float64
			if img.Format == ui.NV12 {
				o := (y/2)*img.Strides[1] + (x/2)*2
				cb, cr = float64(img.Planes[1][o]), float64(img.Planes[1][o+1])
			} else {
				cb = float64(img.Planes[1][(y/2)*img.Strides[1]+x/2])
				cr = float64(img.Planes[2][(y/2)*img.Strides[2]+x/2])
			}
			var l, u, v float64
			if img.FullRange {
				l, u, v = yy/255, (cb-128)/255, (cr-128)/255
			} else {
				l, u, v = (yy-16)/219, (cb-128)/224, (cr-128)/224
			}
			r := l + 2*(1-kr)*v
			b := l + 2*(1-kb)*u
			g := (l - kr*r - kb*b) / kg
			o := out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = clamp(r*255), clamp(g*255), clamp(b*255), 255
		}
	}
	return out
}
