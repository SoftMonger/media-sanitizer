package cleaner

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func TestStripJPEGMetadataPreservesImageData(t *testing.T) {
	input := []byte{
		0xff, 0xd8,
		0xff, 0xe0, 0x00, 0x04, 0x01, 0x02,
		0xff, 0xe1, 0x00, 0x04, 0x03, 0x04,
		0xff, 0xda, 0x00, 0x04, 0x00, 0x00,
		0x11, 0xff, 0x00, 0x22, 0xff, 0xd9,
	}
	var output bytes.Buffer
	if err := stripJPEGMetadata(bytes.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	want := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x04, 0x01, 0x02, 0xff, 0xda, 0x00, 0x04, 0x00, 0x00, 0x11, 0xff, 0x00, 0x22, 0xff, 0xd9}
	if !bytes.Equal(output.Bytes(), want) {
		t.Fatalf("unexpected JPEG output: %x", output.Bytes())
	}
}

func TestStripPNGMetadataPreservesICCAndImageChunks(t *testing.T) {
	var input bytes.Buffer
	input.Write([]byte("\x89PNG\r\n\x1a\n"))
	writePNGChunk(&input, "IHDR", []byte{1})
	var iccChunk bytes.Buffer
	writePNGChunk(&iccChunk, "iCCP", []byte("ICC Profile\x00\x00compressed-profile"))
	input.Write(iccChunk.Bytes())
	writePNGChunk(&input, "tEXt", []byte("Software\x00camera"))
	writePNGChunk(&input, "zTXt", []byte("Comment\x00\x00text"))
	writePNGChunk(&input, "iTXt", []byte("Description\x00\x00\x00\x00\x00text"))
	writePNGChunk(&input, "eXIf", []byte("EXIF_PRIVATE"))
	writePNGChunk(&input, "tIME", []byte("TIME_PRIVATE"))
	writePNGChunk(&input, "tRNS", []byte{0})
	var idatChunk bytes.Buffer
	writePNGChunk(&idatChunk, "IDAT", []byte{2, 3})
	input.Write(idatChunk.Bytes())
	writePNGChunk(&input, "IEND", nil)
	var output bytes.Buffer
	if err := stripPNGMetadata(bytes.NewReader(input.Bytes()), &output); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"Software", "Comment", "Description", "EXIF_PRIVATE", "TIME_PRIVATE"} {
		if bytes.Contains(output.Bytes(), []byte(marker)) {
			t.Fatalf("PNG metadata %q was retained", marker)
		}
	}
	if !bytes.Contains(output.Bytes(), []byte("tRNS")) || !bytes.Contains(output.Bytes(), []byte("IDAT")) {
		t.Fatal("image or transparency chunks were not retained")
	}
	if !bytes.Contains(output.Bytes(), iccChunk.Bytes()) {
		t.Fatal("ICC profile chunk was changed or removed")
	}
	if !bytes.Contains(output.Bytes(), idatChunk.Bytes()) {
		t.Fatal("image data chunk was changed or removed")
	}
}

func TestStripWebPMetadataRewritesContainerSizeAndFlags(t *testing.T) {
	var input bytes.Buffer
	input.WriteString("RIFF")
	input.Write(make([]byte, 4))
	input.WriteString("WEBP")
	writeWebPChunk(&input, "VP8X", []byte{0x2c, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	writeWebPChunk(&input, "EXIF", []byte("gps"))
	writeWebPChunk(&input, "XMP ", []byte("history"))
	writeWebPChunk(&input, "VP8 ", []byte{1, 2, 3})
	binary.LittleEndian.PutUint32(input.Bytes()[4:8], uint32(input.Len()-8))
	var output bytes.Buffer
	if err := stripWebPMetadata(bytes.NewReader(input.Bytes()), &output); err != nil {
		t.Fatal(err)
	}
	result := output.Bytes()
	if bytes.Contains(result, []byte("EXIF")) || bytes.Contains(result, []byte("XMP ")) {
		t.Fatal("WebP metadata chunk was retained")
	}
	if got, want := binary.LittleEndian.Uint32(result[4:8]), uint32(len(result)-8); got != want {
		t.Fatalf("invalid RIFF size: got %d, want %d", got, want)
	}
	if result[20]&0x0c != 0 {
		t.Fatal("WebP EXIF or XMP feature flag was retained")
	}
}

func writePNGChunk(dst io.Writer, name string, payload []byte) {
	var header [8]byte
	binary.BigEndian.PutUint32(header[:4], uint32(len(payload)))
	copy(header[4:], name)
	_, _ = dst.Write(header[:])
	_, _ = dst.Write(payload)
	_, _ = dst.Write([]byte{0, 0, 0, 0})
}

func writeWebPChunk(dst io.Writer, name string, payload []byte) {
	var header [8]byte
	copy(header[:4], name)
	binary.LittleEndian.PutUint32(header[4:], uint32(len(payload)))
	_, _ = dst.Write(header[:])
	_, _ = dst.Write(payload)
	if len(payload)%2 != 0 {
		_, _ = dst.Write([]byte{0})
	}
}
