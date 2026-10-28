package pdf

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

// imagePage is a page drawing image xobj (object 5) with content.
func imagePage(content, xobj string) []byte {
	return build(
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 600 800] >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>",
		stream("", content),
		xobj,
	)
}

func TestImages(t *testing.T) {
	// 2×1 RGB: red then blue.
	xobj := stream("/Type /XObject /Subtype /Image /Width 2 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8", "\xff\x00\x00\x00\x00\xff")
	for _, c := range []struct {
		name, cm    string
		left, right byte // the red channel of the left and right pixels
	}{
		{"upright", "100 0 0 50 10 20 cm", 0xff, 0},
		{"mirrored", "-100 0 0 50 110 20 cm", 0, 0xff},
	} {
		f, err := Open(imagePage("q "+c.cm+" /Im1 Do Q", xobj))
		if err != nil {
			t.Fatal(err)
		}
		_, _, ims := f.Pages()[0].Content()
		if len(ims) != 1 {
			t.Fatalf("%s: %d images", c.name, len(ims))
		}
		im := ims[0]
		if im.X0 != 10 || im.X1 != 110 || im.Y0 != 730 || im.Y1 != 780 || im.Key != "5 0 R" {
			t.Errorf("%s: box %v %v %v %v key %q", c.name, im.X0, im.Y0, im.X1, im.Y1, im.Key)
		}
		data, ext, err := im.Encode()
		if err != nil || ext != "png" {
			t.Fatalf("%s: %v %q", c.name, err, ext)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		l, _, _, _ := img.At(0, 0).RGBA()
		r, _, _, _ := img.At(1, 0).RGBA()
		if byte(l>>8) != c.left || byte(r>>8) != c.right {
			t.Errorf("%s: red %d %d, want %d %d", c.name, l>>8, r>>8, c.left, c.right)
		}
	}
}

func TestImageFormats(t *testing.T) {
	// An indexed gray image, 4 bits a pixel, and a JPEG 2000 one.
	indexed := stream("/Subtype /Image /Width 2 /Height 1 /ColorSpace [/Indexed /DeviceGray 1 <00ff>] /BitsPerComponent 4", "\x10")
	f, _ := Open(imagePage("q 10 0 0 10 0 0 cm /Im1 Do Q", indexed))
	_, _, ims := f.Pages()[0].Content()
	data, ext, err := ims[0].Encode()
	if err != nil || ext != "png" {
		t.Fatalf("indexed: %v %q", err, ext)
	}
	img, _ := png.Decode(bytes.NewReader(data))
	if a, _, _, _ := img.At(0, 0).RGBA(); a>>8 != 0xff {
		t.Errorf("indexed: first pixel %d, want white", a>>8)
	}
	jpx := stream("/Subtype /Image /Width 2 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /JPXDecode", "xx")
	f, _ = Open(imagePage("q 10 0 0 10 0 0 cm /Im1 Do Q", jpx))
	_, _, ims = f.Pages()[0].Content()
	if _, _, err := ims[0].Encode(); err != ErrImageFormat {
		t.Errorf("JPEG 2000: %v, want ErrImageFormat", err)
	}
}

func TestFontStyle(t *testing.T) {
	for _, c := range []struct {
		name               string
		bold, italic, mono bool
	}{
		{"Arial-BoldMT", true, false, false},
		{"TimesNewRomanPS-BoldItalicMT", true, true, false},
		{"MinionPro-It", false, true, false},
		{"NimbusRomNo9L-Medi", true, false, false},
		{"NimbusRomNo9L-ReguItal", false, true, false},
		{"CMBX10", true, false, false},
		{"CMTI10", false, true, false},
		{"CMTT10", false, false, true},
		{"CourierNewPSMT", false, false, true},
		{"Helvetica", false, false, false},
	} {
		ft := &font{name: c.name}
		ft.style(nil, nil)
		if ft.bold != c.bold || ft.italic != c.italic || ft.mono != c.mono {
			t.Errorf("%s: bold %v italic %v mono %v", c.name, ft.bold, ft.italic, ft.mono)
		}
	}
}

func TestTruncatedJPEG(t *testing.T) {
	// A JPEG cut short is no figure as it is: Encode fails, so that the
	// caller crops the page instead.
	img := image.NewGray(image.Rect(0, 0, 32, 32))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		data []byte
		ok   bool
	}{
		{"whole", buf.Bytes(), true},
		{"cut", buf.Bytes()[:buf.Len()/2], false},
	} {
		xobj := stream("/Subtype /Image /Width 32 /Height 32 /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /DCTDecode", string(c.data))
		f, _ := Open(imagePage("q 10 0 0 10 0 0 cm /Im1 Do Q", xobj))
		_, _, ims := f.Pages()[0].Content()
		data, ext, err := ims[0].Encode()
		if c.ok && (err != nil || ext != "jpg" || !bytes.Equal(data, c.data)) {
			t.Errorf("%s: %v %q, want the JPEG as it is", c.name, err, ext)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: %d bytes of %s, want an error", c.name, len(data), ext)
		}
	}
}
