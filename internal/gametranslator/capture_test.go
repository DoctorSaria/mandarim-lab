package gametranslator

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestParseRegion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    Region
		wantErr bool
	}{
		{name: "comma_separated", in: "100,820,1720,160", want: Region{X: 100, Y: 820, W: 1720, H: 160}},
		{name: "slurp_format", in: "50, 900 1200x140\n", want: Region{X: 50, Y: 900, W: 1200, H: 140}},
		{name: "empty", in: "   ", want: Region{}},
		{name: "zero_width_error", in: "0,0,0,100", wantErr: true},
		{name: "invalid_tokens", in: "10,20,30", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRegion(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ParseRegion(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestFrameDiffAndProfileStore(t *testing.T) {
	t.Parallel()

	mkPNG := func(c color.RGBA) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 64, 32))
		for y := 0; y < 32; y++ {
			for x := 0; x < 64; x++ {
				img.Set(x, y, c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	sigDark, err := ComputeFrameSignature(mkPNG(color.RGBA{10, 10, 10, 255}))
	if err != nil {
		t.Fatalf("ComputeFrameSignature dark: %v", err)
	}
	sigDark2, _ := ComputeFrameSignature(mkPNG(color.RGBA{10, 10, 10, 255}))
	sigLight, _ := ComputeFrameSignature(mkPNG(color.RGBA{240, 240, 240, 255}))

	if d := FrameDelta(sigDark, sigDark2); d != 0 {
		t.Fatalf("identical frame delta = %f, want 0", d)
	}
	if d := FrameDelta(sigDark, sigLight); d < 200 {
		t.Fatalf("distinct frame delta = %f, want >= 200", d)
	}

	ps, err := OpenProfileStore(t.TempDir() + "/profiles.json")
	if err != nil {
		t.Fatalf("OpenProfileStore: %v", err)
	}
	prof := ps.Get("endfield")
	prof.Region = Region{X: 200, Y: 800, W: 1200, H: 140}
	prof.OverlayMode = OverlayModeCover
	if _, err := ps.Save(prof); err != nil {
		t.Fatalf("Save profile: %v", err)
	}

	psReload, err := OpenProfileStore(ps.path)
	if err != nil {
		t.Fatalf("reload OpenProfileStore: %v", err)
	}
	reloaded := psReload.Get("endfield")
	if reloaded.OverlayMode != OverlayModeCover || reloaded.Region != prof.Region {
		t.Fatalf("unexpected reloaded profile: %+v", reloaded)
	}
}

func TestFrameChangeAndLatestPendingFrame(t *testing.T) {
	original := make([]uint8, sigWidth*sigHeight)
	next := bytes.Clone(original)
	next[101], next[102] = 23, 28
	if FrameDelta(original, next) >= 1.8 || !frameChanged(original, next) {
		t.Fatal("uma alteração concentrada na região da legenda deve disparar OCR")
	}
	queue := make(chan capturedFrame, 1)
	for i := range 5 {
		offerFrame(queue, capturedFrame{revision: uint64(i)})
	}
	if len(queue) != 1 || (<-queue).revision != 4 {
		t.Fatal("o consumidor deve receber o quadro pendente mais recente")
	}
}
