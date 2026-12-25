package macos

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// AXElement describes one interactive macOS Accessibility UI element normalized into [0..1] display coordinates.
type AXElement struct {
	ID    int     `json:"id"`
	Role  string  `json:"role"`
	Label string  `json:"label"`
	Value string  `json:"value,omitempty"`
	CX    float64 `json:"cx"`
	CY    float64 `json:"cy"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
}

// AXSnapshot holds the frontmost app's interactive UI controls on a target macOS display.
type AXSnapshot struct {
	App      string      `json:"app"`
	Window   string      `json:"window"`
	Display  int         `json:"display"`
	Trusted  bool        `json:"trusted"`
	Elements []AXElement `json:"elements"`
}

// FindByID returns the AXElement with the matching 1-based Set-of-Marks ID.
func (s *AXSnapshot) FindByID(id int) (AXElement, bool) {
	if s == nil || id <= 0 {
		return AXElement{}, false
	}
	for _, el := range s.Elements {
		if el.ID == id {
			return el, true
		}
	}
	return AXElement{}, false
}

// CaptureAXTree invokes the signed visor-capture --ax-tree helper to fetch the frontmost app's
// interactive Accessibility UI tree normalized to the specified display.
func CaptureAXTree(displayIdx, maxElements int) (*AXSnapshot, error) {
	helper := findNativeInputHelper()
	if helper == "" {
		return nil, fmt.Errorf("visor-capture helper unavailable")
	}
	if displayIdx <= 0 {
		displayIdx = 1
	}
	if maxElements <= 0 || maxElements > 90 {
		maxElements = 55
	}
	ctx, cancel := context.WithTimeout(context.Background(), 650*time.Millisecond)
	defer cancel()

	out, err := exec.CommandContext(ctx, helper, "--ax-tree", "--display", strconv.Itoa(displayIdx), "--max-elements", strconv.Itoa(maxElements)).Output()
	if err != nil {
		return nil, err
	}
	var snap AXSnapshot
	if err := json.Unmarshal(bytes.TrimSpace(out), &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// FormatAXCatalog builds a compact, token-efficient element table for Vision/Computer-Use prompts.
func FormatAXCatalog(snap *AXSnapshot) string {
	if snap == nil {
		return ""
	}
	var sb strings.Builder
	if snap.App != "" || snap.Window != "" {
		sb.WriteString(fmt.Sprintf("前台应用: %s", snap.App))
		if snap.Window != "" {
			sb.WriteString(fmt.Sprintf(" | 窗口: %s", snap.Window))
		}
		sb.WriteByte('\n')
	}
	if len(snap.Elements) == 0 {
		return strings.TrimSpace(sb.String())
	}
	sb.WriteString("可交互控件标号（对应截图中橘色边框的数字标签，优先按 target_id / element_id 精准点击）:\n")
	for _, el := range snap.Elements {
		sb.WriteString(fmt.Sprintf("[%d] %s", el.ID, el.Role))
		if el.Label != "" {
			sb.WriteString(fmt.Sprintf(" %q", el.Label))
		}
		if el.Value != "" {
			sb.WriteString(fmt.Sprintf(" val=%q", el.Value))
		}
		sb.WriteString(fmt.Sprintf(" @(%.3f,%.3f)\n", el.CX, el.CY))
	}
	return strings.TrimSpace(sb.String())
}

// 3x5 crisp bitmap font for digits 0-9 (used for zero-dependency Set-of-Marks badges)
var somDigit3x5 = [10][5]uint8{
	{0b111, 0b101, 0b101, 0b101, 0b111}, // 0
	{0b010, 0b110, 0b010, 0b010, 0b111}, // 1
	{0b111, 0b001, 0b111, 0b100, 0b111}, // 2
	{0b111, 0b001, 0b111, 0b001, 0b111}, // 3
	{0b101, 0b101, 0b111, 0b001, 0b001}, // 4
	{0b111, 0b100, 0b111, 0b001, 0b111}, // 5
	{0b111, 0b100, 0b111, 0b101, 0b111}, // 6
	{0b111, 0b001, 0b010, 0b010, 0b010}, // 7
	{0b111, 0b101, 0b111, 0b101, 0b111}, // 8
	{0b111, 0b101, 0b111, 0b001, 0b111}, // 9
}

// AnnotateSetOfMarksJPEG overlays compact numbered Set-of-Marks badges onto a copy of the screenshot
// so Vision/Computer-Use models can reference macOS Accessibility controls with 100% pixel accuracy.
func AnnotateSetOfMarksJPEG(imgB64 string, snap *AXSnapshot) string {
	if snap == nil || len(snap.Elements) == 0 || imgB64 == "" {
		return imgB64
	}
	raw, err := base64.StdEncoding.DecodeString(imgB64)
	if err != nil {
		return imgB64
	}
	src, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return imgB64
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 100 || h < 100 {
		return imgB64
	}

	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)

	scale := 2
	if w < 900 {
		scale = 1
	}
	badgeBg := color.RGBA{R: 20, G: 22, B: 28, A: 235}
	badgeBorder := color.RGBA{R: 232, G: 93, B: 42, A: 255} // Visor vermilion #E85D2A
	boxBorder := color.RGBA{R: 232, G: 93, B: 42, A: 180}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}

	for _, el := range snap.Elements {
		x0 := int(math.Round(el.X * float64(w-1)))
		y0 := int(math.Round(el.Y * float64(h-1)))
		x1 := int(math.Round((el.X + el.W) * float64(w-1)))
		y1 := int(math.Round((el.Y + el.H) * float64(h-1)))
		if x1 <= x0+2 || y1 <= y0+2 {
			continue
		}
		drawRectOutline(rgba, x0, y0, x1, y1, boxBorder)

		digits := strconv.Itoa(el.ID)
		charW := 3 * scale
		gap := scale
		padX := 3 * scale
		padY := 2 * scale
		textW := len(digits)*charW + (len(digits)-1)*gap
		textH := 5 * scale
		bw := textW + padX*2
		bh := textH + padY*2

		bx := x0
		by := y0 - bh + 2
		if by < 2 {
			by = y0 + 1
		}
		if bx+bw >= w-2 {
			bx = w - bw - 2
		}
		if bx < 2 {
			bx = 2
		}

		fillRectAlpha(rgba, bx, by, bx+bw, by+bh, badgeBg)
		drawRectOutline(rgba, bx, by, bx+bw, by+bh, badgeBorder)

		curX := bx + padX
		curY := by + padY
		for _, ch := range digits {
			d := int(ch - '0')
			if d < 0 || d > 9 {
				continue
			}
			glyph := somDigit3x5[d]
			for row := 0; row < 5; row++ {
				bits := glyph[row]
				for col := 0; col < 3; col++ {
					if (bits & (1 << uint(2-col))) != 0 {
						fillRectAlpha(rgba, curX+col*scale, curY+row*scale, curX+(col+1)*scale, curY+(row+1)*scale, white)
					}
				}
			}
			curX += charW + gap
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 78}); err != nil {
		return imgB64
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func fillRectAlpha(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	b := img.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	a := uint32(c.A)
	invA := 255 - a
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if a >= 255 {
				img.SetRGBA(x, y, c)
			} else {
				dst := img.RGBAAt(x, y)
				img.SetRGBA(x, y, color.RGBA{
					R: uint8((uint32(c.R)*a + uint32(dst.R)*invA) / 255),
					G: uint8((uint32(c.G)*a + uint32(dst.G)*invA) / 255),
					B: uint8((uint32(c.B)*a + uint32(dst.B)*invA) / 255),
					A: 255,
				})
			}
		}
	}
}

func drawRectOutline(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	fillRectAlpha(img, x0, y0, x1, y0+1, c)
	fillRectAlpha(img, x0, y1-1, x1, y1, c)
	fillRectAlpha(img, x0, y0, x0+1, y1, c)
	fillRectAlpha(img, x1-1, y0, x1, y1, c)
}
