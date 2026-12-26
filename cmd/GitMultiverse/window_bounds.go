package main

// WindowBoundsPlan holds clamped window dimensions and the logical work area they target.
type WindowBoundsPlan struct {
	Width     int
	Height    int
	MinWidth  int
	MinHeight int
	MaxWidth  int
	MaxHeight int
	WorkX     int
	WorkY     int
	WorkW     int
	WorkH     int
}

// FitWindowBoundsToWorkArea clamps desired, minimum, and maximum window sizes (in logical DIPs)
// so a window never overflows the active monitor's usable work area (excluding taskbars/docks)
// regardless of resolution or DPI scaling.
func FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, workX, workY, workW, workH, margin int) WindowBoundsPlan {
	if margin < 0 {
		margin = 0
	}
	if workW <= 0 || workH <= 0 {
		w := desiredW
		if w < minW {
			w = minW
		}
		h := desiredH
		if h < minH {
			h = minH
		}
		return WindowBoundsPlan{
			Width:     w,
			Height:    h,
			MinWidth:  minW,
			MinHeight: minH,
			MaxWidth:  maxW,
			MaxHeight: maxH,
		}
	}

	availW := workW - margin
	if availW < 360 {
		availW = workW
	}
	availH := workH - margin
	if availH < 300 {
		availH = workH
	}

	safeMinW := minW
	if safeMinW < 0 {
		safeMinW = 0
	}
	if safeMinW > availW {
		safeMinW = availW
	}

	safeMinH := minH
	if safeMinH < 0 {
		safeMinH = 0
	}
	if safeMinH > availH {
		safeMinH = availH
	}

	safeMaxW := maxW
	if safeMaxW > 0 {
		if safeMaxW > workW {
			safeMaxW = workW
		}
		if safeMaxW < safeMinW {
			safeMaxW = safeMinW
		}
	}

	safeMaxH := maxH
	if safeMaxH > 0 {
		if safeMaxH > workH {
			safeMaxH = workH
		}
		if safeMaxH < safeMinH {
			safeMaxH = safeMinH
		}
	}

	fitW := desiredW
	if fitW <= 0 {
		fitW = safeMinW
	}
	if fitW < safeMinW {
		fitW = safeMinW
	}
	if safeMaxW > 0 && fitW > safeMaxW {
		fitW = safeMaxW
	}
	if fitW > availW {
		fitW = availW
	}

	fitH := desiredH
	if fitH <= 0 {
		fitH = safeMinH
	}
	if fitH < safeMinH {
		fitH = safeMinH
	}
	if safeMaxH > 0 && fitH > safeMaxH {
		fitH = safeMaxH
	}
	if fitH > availH {
		fitH = availH
	}

	return WindowBoundsPlan{
		Width:     fitW,
		Height:    fitH,
		MinWidth:  safeMinW,
		MinHeight: safeMinH,
		MaxWidth:  safeMaxW,
		MaxHeight: safeMaxH,
		WorkX:     workX,
		WorkY:     workY,
		WorkW:     workW,
		WorkH:     workH,
	}
}

// CenterOriginInWorkArea computes centered coordinates strictly bounded inside the work area
// so the titlebar never shifts above WorkY or past horizontal edges.
func CenterOriginInWorkArea(winW, winH, workX, workY, workW, workH int) (int, int) {
	if workW <= 0 || workH <= 0 {
		return 0, 0
	}
	w := winW
	if w > workW {
		w = workW
	}
	h := winH
	if h > workH {
		h = workH
	}
	x := workX + (workW-w)/2
	y := workY + (workH-h)/2
	if x < workX {
		x = workX
	}
	if y < workY {
		y = workY
	}
	return x, y
}
