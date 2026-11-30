//go:build windows

package main

import (
	"bytes"
	"image/png"
	"path/filepath"
	"strconv"
	"unsafe"
)

var themeBrush, themeBackground, themeLogo, logoControl uintptr
var themeText uint32 = 0xdee9ee

type bitmapHeader struct {
	Size                   uint32
	Width, Height          int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	Used, Important        uint32
}

func colorRGB(s string) uint32  { n, _ := strconv.ParseUint(s[1:], 16, 32); return uint32(n) }
func colorRef(n uint32) uintptr { return uintptr((n&255)<<16 | (n & 0xff00) | (n>>16)&255) }
func colorControl(dc uintptr) uintptr {
	gdi.NewProc("SetTextColor").Call(dc, colorRef(themeText))
	gdi.NewProc("SetBkMode").Call(dc, 1)
	return themeBrush
}
func pngBitmap(path, expected string, w, h int, base uint32) uintptr {
	data, e := readLocal(path, 32<<20)
	if e != nil || !hashPattern.MatchString(expected) || digest(data) != expected {
		return 0
	}
	config, e := png.DecodeConfig(bytes.NewReader(data))
	if e != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 {
		return 0
	}
	im, e := png.Decode(bytes.NewReader(data))
	if e != nil {
		return 0
	}
	info := bitmapHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var ptr unsafe.Pointer
	bitmap, _, _ := gdi.NewProc("CreateDIBSection").Call(0, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if bitmap == 0 {
		return 0
	}
	pixels := unsafe.Slice((*uint32)(ptr), w*h)
	bounds := im.Bounds()
	// Fit the original logo into its header area without stretching it.
	drawWidth, drawHeight := w, h
	if int64(w)*int64(bounds.Dy()) > int64(h)*int64(bounds.Dx()) {
		drawWidth = max(1, h*bounds.Dx()/bounds.Dy())
	} else {
		drawHeight = max(1, w*bounds.Dy()/bounds.Dx())
	}
	left, top := (w-drawWidth)/2, (h-drawHeight)/2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			pixels[y*w+x] = 0xff000000 | base
			if x < left || x >= left+drawWidth || y < top || y >= top+drawHeight {
				continue
			}
			r, g, b, a := im.At(bounds.Min.X+(x-left)*bounds.Dx()/drawWidth, bounds.Min.Y+(y-top)*bounds.Dy()/drawHeight).RGBA()
			alpha := uint32(65535) - a
			r += ((base >> 16) & 255) * 257 * alpha / 65535
			g += ((base >> 8) & 255) * 257 * alpha / 65535
			b += (base & 255) * 257 * alpha / 65535
			pixels[y*w+x] = 0xff000000 | (r>>8)<<16 | (g>>8)<<8 | b>>8
		}
	}
	return bitmap
}
func applyBrand(b branding, dir string) {
	if !colorPattern.MatchString(b.BackgroundColor) || !colorPattern.MatchString(b.TextColor) {
		return
	}
	base := colorRGB(b.BackgroundColor)
	themeText = colorRGB(b.TextColor)
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(colorRef(base))
	if themeBrush != 0 {
		gdi.NewProc("DeleteObject").Call(themeBrush)
	}
	themeBrush = brush
	ui("SetClassLongPtrW", window, ^uintptr(9), themeBrush)
	ui("SetWindowTextW", window, uintptr(unsafe.Pointer(wide(b.Name+" · Launcher"))))
	ui("SetWindowTextW", heading, uintptr(unsafe.Pointer(wide(b.Name))))
	ui("SetWindowTextW", subtitle, uintptr(unsafe.Pointer(wide(b.ServerAddress))))
	if themeBackground != 0 {
		gdi.NewProc("DeleteObject").Call(themeBackground)
		themeBackground = 0
	}
	if b.Background != "" {
		themeBackground = pngBitmap(filepath.Join(dir, b.Background), b.Files[b.Background], 600, 530, base)
	}
	if logoControl == 0 {
		logoControl = control("STATIC", "", 0x0e, 154, 14, 280, 180, 0, 10, 400)
	}
	var bitmap uintptr
	if b.Logo != "" {
		bitmap = pngBitmap(filepath.Join(dir, b.Logo), b.Files[b.Logo], int(px(280)), int(px(180)), base)
	}
	ui("SendMessageW", logoControl, 0x0172, 0, bitmap)
	if themeLogo != 0 {
		gdi.NewProc("DeleteObject").Call(themeLogo)
	}
	themeLogo = bitmap
	if bitmap != 0 {
		ui("ShowWindow", logoControl, 1)
		ui("ShowWindow", heading, 0)
	} else {
		ui("ShowWindow", logoControl, 0)
		ui("ShowWindow", heading, 1)
	}
	ui("InvalidateRect", window, 0, 1)
}
func paintBackground(dc uintptr) uintptr {
	if themeBackground == 0 {
		return 0
	}
	compatible, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	old, _, _ := gdi.NewProc("SelectObject").Call(compatible, themeBackground)
	var rect struct{ Left, Top, Right, Bottom int32 }
	ui("GetClientRect", window, uintptr(unsafe.Pointer(&rect)))
	gdi.NewProc("StretchBlt").Call(dc, 0, 0, uintptr(rect.Right), uintptr(rect.Bottom), compatible, 0, 0, 600, 530, 0x00cc0020)
	gdi.NewProc("SelectObject").Call(compatible, old)
	gdi.NewProc("DeleteDC").Call(compatible)
	return 1
}
