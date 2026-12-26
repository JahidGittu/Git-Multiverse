//go:build !windows

package main

import (
	"context"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func platformComputeStartupBounds(desiredW, desiredH, minW, minH, maxW, maxH, margin int) WindowBoundsPlan {
	return FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, 0, 0, 0, 0, margin)
}

func platformApplyWindowBoundsAndCenter(
	ctx context.Context,
	_ string,
	desiredW, desiredH, minW, minH, maxW, maxH, margin int,
	maximized bool,
) {
	if ctx == nil {
		return
	}

	workW, workH := 0, 0
	if screens, err := wailsRuntime.ScreenGetAll(ctx); err == nil {
		for _, s := range screens {
			if s.IsCurrent || (workW == 0 && s.IsPrimary) || workW == 0 {
				w := s.Size.Width
				h := s.Size.Height
				if w > 0 && h > 0 {
					// Reserve space for desktop top bars / docks when ScreenGetAll reports full dimensions.
					if h > 540 {
						h -= 48
					}
					workW = w
					workH = h
					if s.IsCurrent {
						break
					}
				}
			}
		}
	}

	plan := FitWindowBoundsToWorkArea(desiredW, desiredH, minW, minH, maxW, maxH, 0, 0, workW, workH, margin)
	wailsRuntime.WindowSetMaxSize(ctx, plan.MaxWidth, plan.MaxHeight)
	wailsRuntime.WindowSetMinSize(ctx, plan.MinWidth, plan.MinHeight)
	if maximized {
		wailsRuntime.WindowMaximise(ctx)
		return
	}
	wailsRuntime.WindowSetSize(ctx, plan.Width, plan.Height)
	wailsRuntime.WindowCenter(ctx)
}
