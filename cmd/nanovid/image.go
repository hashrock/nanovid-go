package main

import (
	"bufio"
	"image"
	"image/png"
	"os"
)

type imageRGBA = image.RGBA

type imageRGBAer = image.Image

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
