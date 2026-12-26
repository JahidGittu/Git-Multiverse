package main

import "testing"

func TestFitWindowBoundsToWorkArea_MultiResolution(t *testing.T) {
	tests := []struct {
		name     string
		desiredW int
		desiredH int
		minW     int
		minH     int
		maxW     int
		maxH     int
		workX    int
		workY    int
		workW    int
		workH    int
		margin   int
		wantW    int
		wantH    int
		wantMinW int
		wantMinH int
	}{
		{
			name:     "Desktop 1080p at 100% fits default 1280x820 cleanly",
			desiredW: 1280, desiredH: 820,
			minW: 960, minH: 640,
			workW: 1920, workH: 1032, margin: 24,
			wantW: 1280, wantH: 820, wantMinW: 960, wantMinH: 640,
		},
		{
			name:     "Laptop 1080p at 150% DPI (1280x672 work area) clamps height safely inside work area",
			desiredW: 1280, desiredH: 820,
			minW: 960, minH: 640,
			workW: 1280, workH: 672, margin: 24,
			wantW: 1256, wantH: 648, wantMinW: 960, wantMinH: 640,
		},
		{
			name:     "Compact 1366x768 laptop (1366x720 work area) clamps height from 820 down to 696",
			desiredW: 1280, desiredH: 820,
			minW: 960, minH: 640,
			workW: 1366, workH: 720, margin: 24,
			wantW: 1280, wantH: 696, wantMinW: 960, wantMinH: 640,
		},
		{
			name:     "Ultra-compact netbook 1024x600 shrinks min size cleanly below 960x640",
			desiredW: 1280, desiredH: 820,
			minW: 960, minH: 640,
			workW: 1024, workH: 552, margin: 24,
			wantW: 1000, wantH: 528, wantMinW: 960, wantMinH: 528,
		},
		{
			name:     "Stale large external monitor bounds (1600x1000) re-opened on 1280x672 laptop",
			desiredW: 1600, desiredH: 1000,
			minW: 960, minH: 640,
			workW: 1280, workH: 672, margin: 24,
			wantW: 1256, wantH: 648, wantMinW: 960, wantMinH: 640,
		},
		{
			name:     "Installer wizard 740x600 fits cleanly on 1280x672 logical screen",
			desiredW: 740, desiredH: 600,
			minW: 560, minH: 450,
			maxW: 840, maxH: 700,
			workW: 1280, workH: 672, margin: 24,
			wantW: 740, wantH: 600, wantMinW: 560, wantMinH: 450,
		},
		{
			name:     "Installer wizard shrinks smoothly on very short 1024x540 display",
			desiredW: 740, desiredH: 600,
			minW: 560, minH: 450,
			maxW: 840, maxH: 700,
			workW: 1024, workH: 540, margin: 24,
			wantW: 740, wantH: 516, wantMinW: 560, wantMinH: 450,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FitWindowBoundsToWorkArea(
				tc.desiredW, tc.desiredH,
				tc.minW, tc.minH,
				tc.maxW, tc.maxH,
				tc.workX, tc.workY, tc.workW, tc.workH,
				tc.margin,
			)
			if got.Width != tc.wantW || got.Height != tc.wantH {
				t.Fatalf("expected size %dx%d, got %dx%d", tc.wantW, tc.wantH, got.Width, got.Height)
			}
			if got.MinWidth != tc.wantMinW || got.MinHeight != tc.wantMinH {
				t.Fatalf("expected min %dx%d, got %dx%d", tc.wantMinW, tc.wantMinH, got.MinWidth, got.MinHeight)
			}
			if got.Width > tc.workW || got.Height > tc.workH {
				t.Fatalf("window %dx%d overflows work area %dx%d", got.Width, got.Height, tc.workW, tc.workH)
			}
		})
	}
}

func TestCenterOriginInWorkArea_NeverClipsAboveOrOutside(t *testing.T) {
	// Secondary monitor starting at x=1920 with top taskbar y=48
	x, y := CenterOriginInWorkArea(1256, 648, 1920, 48, 1280, 672)
	if x != 1932 || y != 60 {
		t.Fatalf("expected centered (1932, 60), got (%d, %d)", x, y)
	}
	if x < 1920 || y < 48 {
		t.Fatalf("window origin (%d, %d) clipped before work area (1920, 48)", x, y)
	}
	if x+1256 > 1920+1280 || y+648 > 48+672 {
		t.Fatalf("window bottom/right exceeded work area")
	}

	// Defensive clamping even if caller passes oversized window height
	ox, oy := CenterOriginInWorkArea(1400, 900, 0, 40, 1280, 680)
	if ox != 0 || oy != 40 {
		t.Fatalf("expected oversized origin clamped strictly to (0, 40), got (%d, %d)", ox, oy)
	}
}
