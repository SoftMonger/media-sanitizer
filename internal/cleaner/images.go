package cleaner

import (
	"encoding/binary"
	"fmt"
	"io"
)

func stripJPEGMetadata(src io.Reader, dst io.Writer) error {
	header := make([]byte, 2)
	if _, err := io.ReadFull(src, header); err != nil {
		return fmt.Errorf("read JPEG header: %w", err)
	}
	if header[0] != 0xff || header[1] != 0xd8 {
		return fmt.Errorf("invalid JPEG signature")
	}
	if _, err := dst.Write(header); err != nil {
		return err
	}

	for {
		markerPrefix, err := readByte(src)
		if err != nil {
			return fmt.Errorf("read JPEG marker: %w", err)
		}
		if markerPrefix != 0xff {
			return fmt.Errorf("invalid JPEG marker")
		}
		marker, err := readByte(src)
		if err != nil {
			return err
		}
		for marker == 0xff {
			marker, err = readByte(src)
			if err != nil {
				return err
			}
		}
		if marker == 0xda {
			if err := writeJPEGMarker(dst, marker, nil); err != nil {
				return err
			}
			_, err := io.Copy(dst, src)
			return err
		}
		if marker == 0xd9 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			if err := writeJPEGMarker(dst, marker, nil); err != nil {
				return err
			}
			if marker == 0xd9 {
				return nil
			}
			continue
		}
		lengthBytes := make([]byte, 2)
		if _, err := io.ReadFull(src, lengthBytes); err != nil {
			return fmt.Errorf("read JPEG segment length: %w", err)
		}
		length := int(binary.BigEndian.Uint16(lengthBytes))
		if length < 2 {
			return fmt.Errorf("invalid JPEG segment length")
		}
		payload := make([]byte, length-2)
		if _, err := io.ReadFull(src, payload); err != nil {
			return fmt.Errorf("read JPEG segment: %w", err)
		}
		if marker == 0xda {
			if _, err := dst.Write([]byte{0xff, marker}); err != nil {
				return err
			}
			if _, err := dst.Write(lengthBytes); err != nil {
				return err
			}
			if _, err := dst.Write(payload); err != nil {
				return err
			}
			_, err := io.Copy(dst, src)
			return err
		}
		strip := marker >= 0xe1 && marker <= 0xef || marker == 0xfe
		if !strip {
			if _, err := dst.Write([]byte{0xff, marker}); err != nil {
				return err
			}
			if _, err := dst.Write(lengthBytes); err != nil {
				return err
			}
			if _, err := dst.Write(payload); err != nil {
				return err
			}
		}
	}
}

func writeJPEGMarker(dst io.Writer, marker byte, payload []byte) error {
	if _, err := dst.Write([]byte{0xff, marker}); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil
	}
	if _, err := dst.Write(payload); err != nil {
		return err
	}
	return nil
}

func readByte(src io.Reader) (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(src, b[:])
	return b[0], err
}

func stripPNGMetadata(src io.Reader, dst io.Writer) error {
	signature := make([]byte, 8)
	if _, err := io.ReadFull(src, signature); err != nil {
		return fmt.Errorf("read PNG signature: %w", err)
	}
	if string(signature) != "\x89PNG\r\n\x1a\n" {
		return fmt.Errorf("invalid PNG signature")
	}
	if _, err := dst.Write(signature); err != nil {
		return err
	}
	for {
		var header [8]byte
		if _, err := io.ReadFull(src, header[:]); err != nil {
			return fmt.Errorf("read PNG chunk header: %w", err)
		}
		size := binary.BigEndian.Uint32(header[:4])
		if size > 1<<30 {
			return fmt.Errorf("PNG chunk too large: %d", size)
		}
		chunkType := string(header[4:])
		dataAndCRC := make([]byte, int(size)+4)
		if _, err := io.ReadFull(src, dataAndCRC); err != nil {
			return fmt.Errorf("read PNG chunk %s: %w", chunkType, err)
		}
		removeMetadata := chunkType == "tEXt" ||
			chunkType == "zTXt" ||
			chunkType == "iTXt" ||
			chunkType == "eXIf" ||
			chunkType == "tIME"
		if !removeMetadata {
			if _, err := dst.Write(header[:]); err != nil {
				return err
			}
			if _, err := dst.Write(dataAndCRC); err != nil {
				return err
			}
		}
		if chunkType == "IEND" {
			return nil
		}
	}
}

func stripWebPMetadata(src io.Reader, dst io.Writer) error {
	var header [12]byte
	if _, err := io.ReadFull(src, header[:]); err != nil {
		return fmt.Errorf("read WebP header: %w", err)
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WEBP" {
		return fmt.Errorf("invalid WebP signature")
	}

	chunks := make([]webPChunk, 0, 8)
	for {
		var chunkHeader [8]byte
		_, err := io.ReadFull(src, chunkHeader[:])
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read WebP chunk: %w", err)
		}
		size := binary.LittleEndian.Uint32(chunkHeader[4:])
		if size > 1<<30 {
			return fmt.Errorf("WebP chunk too large: %d", size)
		}
		payload := make([]byte, int(size)+(int(size)&1))
		if _, err := io.ReadFull(src, payload); err != nil {
			return fmt.Errorf("read WebP chunk payload: %w", err)
		}
		name := string(chunkHeader[:4])
		if name != "EXIF" && name != "XMP " && name != "ICCP" {
			chunks = append(chunks, webPChunk{header: chunkHeader, payload: payload})
		}
	}

	hasChunk := make(map[string]bool, len(chunks))
	for _, chunk := range chunks {
		hasChunk[string(chunk.header[:4])] = true
	}
	var bodySize uint64
	for i := range chunks {
		chunk := &chunks[i]
		if string(chunk.header[:4]) == "VP8X" && len(chunk.payload) >= 1 {
			if !hasChunk["ICCP"] {
				chunk.payload[0] &^= 0x20
			}
			if !hasChunk["EXIF"] {
				chunk.payload[0] &^= 0x08
			}
			if !hasChunk["XMP "] {
				chunk.payload[0] &^= 0x04
			}
		}
		bodySize += uint64(len(chunk.header)) + uint64(len(chunk.payload))
	}
	if bodySize > uint64(^uint32(0))-4 {
		return fmt.Errorf("WebP output too large")
	}
	if _, err := dst.Write([]byte("RIFF")); err != nil {
		return err
	}
	var riffSize [4]byte
	binary.LittleEndian.PutUint32(riffSize[:], uint32(bodySize+4))
	if _, err := dst.Write(riffSize[:]); err != nil {
		return err
	}
	if _, err := dst.Write([]byte("WEBP")); err != nil {
		return err
	}
	for _, chunk := range chunks {
		if _, err := dst.Write(chunk.header[:]); err != nil {
			return err
		}
		if _, err := dst.Write(chunk.payload); err != nil {
			return err
		}
	}
	return nil
}

type webPChunk struct {
	header  [8]byte
	payload []byte
}
