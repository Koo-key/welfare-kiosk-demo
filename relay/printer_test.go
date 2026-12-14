package main

import (
	"bytes"
	"math/rand"
	"testing"
)

// ESC/POS 바이트를 다시 그림으로 풀어 보아 원래 그림과 같은지 확인
func decode(t *testing.T, job []byte, dots int) [][]bool {
	var img [][]bool
	blank := func(n int) {
		for i := 0; i < n; i++ {
			img = append(img, make([]bool, dots))
		}
	}
	i := 0
	for i < len(job) {
		switch {
		case bytes.HasPrefix(job[i:], []byte{0x1B, 0x40}), bytes.HasPrefix(job[i:], []byte{0x1B, 0x32}):
			i += 2
		case bytes.HasPrefix(job[i:], []byte{0x1B, 0x33}):
			i += 3
		case bytes.HasPrefix(job[i:], []byte{0x1B, 0x4A}):
			blank(int(job[i+2]))
			i += 3
		case bytes.HasPrefix(job[i:], []byte{0x1D, 0x56}):
			i += 3
		case bytes.HasPrefix(job[i:], []byte{0x1D, 0x76, 0x30}):
			m := job[i+3]
			rb := int(job[i+4]) | int(job[i+5])<<8
			h := int(job[i+6]) | int(job[i+7])<<8
			sc := 1
			if m == 3 {
				sc = 2
			}
			d := job[i+8 : i+8+rb*h]
			for y := 0; y < h; y++ {
				row := make([]bool, dots)
				for x := 0; x < rb*8; x++ {
					if d[y*rb+x/8]&(0x80>>(x%8)) != 0 {
						for dx := 0; dx < sc; dx++ {
							row[x*sc+dx] = true
						}
					}
				}
				for k := 0; k < sc; k++ {
					img = append(img, row)
				}
			}
			i += 8 + rb*h
		case bytes.HasPrefix(job[i:], []byte{0x1B, 0x2A, 33}):
			w := int(job[i+3]) | int(job[i+4])<<8
			d := job[i+5 : i+5+w*3]
			rows := make([][]bool, 24)
			for k := range rows {
				rows[k] = make([]bool, dots)
			}
			for x := 0; x < w; x++ {
				for k := 0; k < 24; k++ {
					if d[x*3+k/8]&(0x80>>(k%8)) != 0 {
						rows[k][x] = true
					}
				}
			}
			img = append(img, rows...)
			i += 5 + w*3
			if job[i] != '\n' {
				t.Fatalf("LF 없음")
			}
			i++
		default:
			t.Fatalf("모르는 바이트 %x at %d", job[i], i)
		}
	}
	return img
}

func TestBuildJob(t *testing.T) {
	for _, mode := range []string{"gsv0", "escstar"} {
		for _, sc := range []int{1, 2} {
			w, h := 576/sc, 300/sc
			r := raster{w: w, h: h, scale: sc, bits: make([]byte, w/8*h)}
			rnd := rand.New(rand.NewSource(1))
			for y := 0; y < h; y++ {
				if y%50 < 20 { // 빈 줄 섞기
					continue
				}
				for x := 0; x < w/8; x++ {
					r.bits[y*(w/8)+x] = byte(rnd.Intn(256))
				}
			}
			p := defaultPrinter()
			p.Image, p.FeedMM, p.Cut = mode, 0, "none"
			img := decode(t, buildJob(p, r, ""), 576)
			for y := 0; y < h*sc; y++ {
				for x := 0; x < 576; x++ {
					want := r.bits[(y/sc)*(w/8)+(x/sc)/8]&(0x80>>((x/sc)%8)) != 0
					got := y < len(img) && img[y][x]
					if want != got {
						t.Fatalf("%s scale %d: (%d,%d) 다름", mode, sc, x, y)
					}
				}
			}
		}
	}
}

func TestParsePrinter(t *testing.T) {
	s := parseSettings([]byte("printer = browser\nprinter_port = com3\nprinter_baud = 115200\nprinter_flow = 없음\nprinter_quality=fast\n"))
	p := s.Printer
	if p.Mode != "browser" || p.Port != "COM3" || p.Baud != 115200 || p.Flow != "none" || p.scale() != 2 {
		t.Fatalf("%+v", p)
	}
	if d := parseSettings(nil).Printer; d.Mode != "serial" || d.Port != "COM5" || d.scale() != 2 {
		t.Fatalf("%+v", d)
	}
}
