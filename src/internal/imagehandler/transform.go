package imagehandler

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// libvips can shrink JPEG/WebP on load, so the Go process never holds a decoded
// full-size image. The fitstrict path needs a second pass to add white padding.
func transformImage(ctx context.Context, source, output string, spec requestSpec, format outputFormat) error {
	if spec.operation == "original" {
		// Re-encoding the full image must not shift its colours, so only the ICC
		// profile survives; EXIF (camera, GPS) and editor blocks are dropped.
		return runVips(ctx, "vips", "copy", source, output+saverOptions(spec.quality, format, "icc"))
	}
	size := fmt.Sprintf("%dx%d", spec.width, spec.height)
	if spec.operation == "shrink" {
		// The trailing ">" only ever shrinks: smaller sources keep their size.
		size += ">"
	}
	if spec.operation == "fitstrict" {
		intermediate := filepath.Join(filepath.Dir(output), "fitted.v")
		if err := runVips(ctx, "vipsthumbnail", source, "--size", size, "--export-profile", "srgb", "--output", intermediate); err != nil {
			return err
		}
		return runVips(ctx, "vips", "gravity", intermediate, output+saverOptions(spec.quality, format, "none"), "centre",
			fmt.Sprint(spec.width), fmt.Sprint(spec.height), "--extend", "white")
	}
	// Variants are converted to sRGB first, so dropping every metadata block,
	// including the profile, keeps the colours. The source metadata used to be
	// copied into each thumbnail: kilobytes per file, tens of them for Photoshop exports.
	args := []string{source, "--size", size, "--export-profile", "srgb", "--output", output + saverOptions(spec.quality, format, "none")}
	if spec.operation == "fill" {
		args = append(args, "--smartcrop", "centre")
	}
	return runVips(ctx, "vipsthumbnail", args...)
}

// keep is a libvips metadata set: "none" or "icc".
func saverOptions(quality int, format outputFormat, keep string) string {
	if format == formatAVIF {
		return fmt.Sprintf("[Q=%d,effort=2,keep=%s]", quality, keep)
	}
	if format == formatJPEG {
		// JPEG has no alpha: flatten transparency onto white (vips defaults to black).
		return fmt.Sprintf("[Q=%d,background=255,keep=%s]", quality, keep)
	}
	return fmt.Sprintf("[Q=%d,keep=%s]", quality, keep)
}

// avifQuality maps a URL quality, which follows the JPEG scale, onto the AVIF
// encoder scale: AVIF Q=85 is far above JPEG q85 in both quality and bytes.
func avifQuality(quality int, factor float64) int {
	if factor <= 0 {
		return quality
	}
	// The epsilon keeps 85*0.7 = 59.4999... at 60.
	q := int(math.Round(float64(quality)*factor + 1e-9))
	if q < 1 {
		return 1
	}
	if q > 100 {
		return 100
	}
	return q
}

func runVips(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "VIPS_CONCURRENCY=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return nil
}
