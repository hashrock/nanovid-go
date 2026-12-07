package sample

import (
	"bufio"
	"encoding/binary"
	"math"
	"os"
)

// WriteToneWAV は seconds 秒の 16bit モノラル WAV を書く。[from, to) 秒だけ freq Hz の音が鳴り、
// ほかは無音。音の位置がずれていないかを確かめるのと、長い素材を作るのに使う（ffmpeg は要らない）。
func WriteToneWAV(path string, rate int, seconds, from, to, freq float64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	n := int(seconds * float64(rate))
	data := uint32(n * 2)
	hdr := []any{
		[4]byte{'R', 'I', 'F', 'F'}, 36 + data, [4]byte{'W', 'A', 'V', 'E'},
		[4]byte{'f', 'm', 't', ' '}, uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16),
		[4]byte{'d', 'a', 't', 'a'}, data,
	}
	for _, v := range hdr {
		if err := binary.Write(w, binary.LittleEndian, v); err != nil {
			f.Close()
			return err
		}
	}
	lo, hi := int(from*float64(rate)), int(to*float64(rate))
	var b [2]byte
	for i := range n {
		var v int16
		if i >= lo && i < hi {
			v = int16(0.5 * 32767 * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)))
		}
		binary.LittleEndian.PutUint16(b[:], uint16(v))
		w.Write(b[:])
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
