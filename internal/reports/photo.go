package reports

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
)

const (
	// About 300 dots per inch at the printed size.
	photoLongEdge = 600
	photoQuality  = 80
	maxPhotoSide  = 1 << 16
	// Decoded size, not file size, is what a hostile or huge image costs.
	maxPhotoPixels      = 40_000_000
	maxDecodedPhotoSize = 160_000_000
)

var errPhotoTooLarge = errors.New("photo dimensions are too large")

// PhotoReader returns the verified bytes of a stored attachment.
type PhotoReader interface {
	ReadPhoto(ctx context.Context, documentID string) ([]byte, error)
}

// photoSlot limits the process to one decoded photo at a time.
var photoSlot = make(chan struct{}, 1)

type reportPhoto struct {
	content       []byte
	width, height int
}

// loadReportPhoto returns a small, upright JPEG. Re-encoding drops the original
// metadata, including any GPS position.
func loadReportPhoto(ctx context.Context, reader PhotoReader, documentID string) (reportPhoto, error) {
	select {
	case photoSlot <- struct{}{}:
		defer func() { <-photoSlot }()
	case <-ctx.Done():
		return reportPhoto{}, ctx.Err()
	}
	content, err := reader.ReadPhoto(ctx, documentID)
	if err != nil {
		return reportPhoto{}, err
	}
	return prepareReportPhoto(content)
}

func prepareReportPhoto(content []byte) (reportPhoto, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return reportPhoto{}, err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxPhotoSide || config.Height > maxPhotoSide {
		return reportPhoto{}, errPhotoTooLarge
	}
	pixels, bytesPerPixel := config.Width*config.Height, 4
	switch {
	case config.ColorModel == color.RGBA64Model, config.ColorModel == color.NRGBA64Model:
		bytesPerPixel = 8
	case format == "jpeg" && progressiveJPEG(content):
		// The decoder also holds every coefficient of a progressive JPEG.
		bytesPerPixel = 12
	}
	if pixels > maxPhotoPixels || pixels*bytesPerPixel > maxDecodedPhotoSize {
		return reportPhoto{}, errPhotoTooLarge
	}
	source, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return reportPhoto{}, err
	}
	scaled := shrink(source, photoLongEdge)
	if format == "jpeg" {
		scaled = orient(scaled, jpegOrientation(content))
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, scaled, &jpeg.Options{Quality: photoQuality}); err != nil {
		return reportPhoto{}, err
	}
	return reportPhoto{content: output.Bytes(), width: scaled.Bounds().Dx(), height: scaled.Bounds().Dy()}, nil
}

// shrink averages source pixels onto a white background. It converts one band
// of rows at a time so a large photo is never held twice.
func shrink(source image.Image, longEdge int) *image.RGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	outWidth, outHeight := width, height
	if long := max(width, height); long > longEdge {
		outWidth, outHeight = max(1, width*longEdge/long), max(1, height*longEdge/long)
	}
	output := image.NewRGBA(image.Rect(0, 0, outWidth, outHeight))
	band := image.NewRGBA(image.Rect(0, 0, width, (height+outHeight-1)/outHeight+1))
	for y := range outHeight {
		top, bottom := y*height/outHeight, (y+1)*height/outHeight
		rows := image.Rect(0, 0, width, bottom-top)
		draw.Draw(band, rows, image.White, image.Point{}, draw.Src)
		draw.Draw(band, rows, source, image.Pt(bounds.Min.X, bounds.Min.Y+top), draw.Over)
		for x := range outWidth {
			left, right := x*width/outWidth, (x+1)*width/outWidth
			var red, green, blue int
			for row := range bottom - top {
				offset := band.PixOffset(left, row)
				for range right - left {
					red += int(band.Pix[offset])
					green += int(band.Pix[offset+1])
					blue += int(band.Pix[offset+2])
					offset += 4
				}
			}
			count := (right - left) * (bottom - top)
			output.SetRGBA(x, y, color.RGBA{R: uint8(red / count), G: uint8(green / count), B: uint8(blue / count), A: 255})
		}
	}
	return output
}

// orient applies an EXIF orientation from 1 to 8.
func orient(source *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return source
	}
	width, height := source.Bounds().Dx(), source.Bounds().Dy()
	outWidth, outHeight := width, height
	if orientation >= 5 {
		outWidth, outHeight = height, width
	}
	output := image.NewRGBA(image.Rect(0, 0, outWidth, outHeight))
	for y := range height {
		for x := range width {
			toX, toY := x, y
			switch orientation {
			case 2:
				toX = width - 1 - x
			case 3:
				toX, toY = width-1-x, height-1-y
			case 4:
				toY = height - 1 - y
			case 5:
				toX, toY = y, x
			case 6:
				toX, toY = height-1-y, x
			case 7:
				toX, toY = height-1-y, width-1-x
			case 8:
				toX, toY = y, width-1-x
			}
			output.SetRGBA(toX, toY, source.RGBAAt(x, y))
		}
	}
	return output
}

// jpegOrientation reads the EXIF orientation tag, or returns 1 when the photo
// has none or its metadata is malformed.
func jpegOrientation(content []byte) int {
	orientation := 1
	walkJPEG(content, func(marker byte, segment []byte) bool {
		if marker == 0xE1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			orientation = tiffOrientation(segment[6:])
			return false
		}
		return true
	})
	return orientation
}

func progressiveJPEG(content []byte) bool {
	progressive := false
	walkJPEG(content, func(marker byte, _ []byte) bool {
		progressive = marker == 0xC2
		return !progressive
	})
	return progressive
}

// walkJPEG visits the header segments before the image data.
func walkJPEG(content []byte, visit func(marker byte, segment []byte) bool) {
	for offset := 2; offset+4 <= len(content) && content[offset] == 0xFF; {
		marker := content[offset+1]
		if marker == 0xFF {
			offset++
			continue
		}
		length := int(binary.BigEndian.Uint16(content[offset+2:]))
		end := offset + 2 + length
		if marker == 0xDA || marker == 0xD9 || length < 2 || end > len(content) || !visit(marker, content[offset+4:end]) {
			return
		}
		offset = end
	}
}

func tiffOrientation(data []byte) int {
	if len(data) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if bytes.HasPrefix(data, []byte("MM")) {
		order = binary.BigEndian
	}
	directory := int64(order.Uint32(data[4:]))
	if directory+2 > int64(len(data)) {
		return 1
	}
	entries := data[directory+2:]
	for range order.Uint16(data[directory:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}
