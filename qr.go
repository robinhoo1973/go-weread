package weread

import (
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// QRLines renders content as terminal half-block rows. The returned lines are
// UTF-8 text suitable for a terminal or the InkBridge QR bitmap converter.
func QRLines(content string) ([]string, error) {
	code, err := qrcode.New(content, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	bitmap := code.Bitmap()
	// Add a two-module quiet zone; WeChat accepts it and terminals look better.
	const quiet = 2
	width := len(bitmap) + quiet*2
	rows := width
	matrix := make([][]bool, rows)
	for y := range matrix {
		matrix[y] = make([]bool, width)
	}
	for y, row := range bitmap {
		for x, on := range row {
			matrix[y+quiet][x+quiet] = on
		}
	}
	lines := make([]string, 0, (rows+1)/2)
	for y := 0; y < rows; y += 2 {
		var b strings.Builder
		b.Grow(width)
		for x := 0; x < width; x++ {
			top := matrix[y][x]
			bottom := y+1 < rows && matrix[y+1][x]
			switch {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		lines = append(lines, b.String())
	}
	return lines, nil
}
