package main

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
)

// Keep Ryoku's palette bridge available on the same native messaging port.
// Expose only the theme roles the original browser host supported.
func browserPalette(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw map[string]string
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	colors := map[string]string{}
	for _, kv := range browserRoleKeys {
		if v := raw[kv[1]]; v != "" {
			colors[kv[0]] = v
		}
	}
	for k, v := range raw {
		if strings.HasPrefix(k, "color") || k == "background" || k == "foreground" || k == "cursor" {
			colors[k] = v
		}
	}
	if len(colors) == 0 {
		return nil
	}
	for _, role := range [][2]string{{"surface_bright", "surface_container_high"}, {"surface_dim", "surface_container_low"}} {
		if colors[role[0]] == "" && colors[role[1]] != "" {
			colors[role[0]] = colors[role[1]]
		}
	}
	mode := "dark"
	hex := strings.TrimPrefix(colors["surface"], "#")
	if rgb, err := strconv.ParseUint(hex, 16, 24); err == nil && len(hex) == 6 {
		r, g, b := rgb>>16, (rgb>>8)&255, rgb&255
		if 299*r+587*g+114*b >= 127500 {
			mode = "light"
		}
	}
	return map[string]any{"mode": mode, "colors": colors}
}

var browserRoleKeys = [][2]string{
	{"surface", "surface"},
	{"surface_bright", "surfaceBright"},
	{"surface_dim", "surfaceDim"},
	{"surface_variant", "surfaceVariant"},
	{"surface_container_lowest", "surfaceContainerLowest"},
	{"surface_container_low", "surfaceContainerLow"},
	{"surface_container", "surfaceContainer"},
	{"surface_container_high", "surfaceContainerHigh"},
	{"surface_container_highest", "surfaceContainerHighest"},
	{"inverse_surface", "inverseSurface"},
	{"inverse_on_surface", "inverseOnSurface"},
	{"inverse_primary", "inversePrimary"},
	{"surface_tint", "surfaceTint"},
	{"primary", "primary"},
	{"primary_container", "primaryContainer"},
	{"secondary", "secondary"},
	{"secondary_container", "secondaryContainer"},
	{"tertiary", "tertiary"},
	{"tertiary_container", "tertiaryContainer"},
	{"error", "error"},
	{"error_container", "errorContainer"},
	{"outline", "outline"},
	{"outline_variant", "outlineVariant"},
	{"on_surface", "onSurface"},
	{"on_surface_variant", "onSurfaceVariant"},
	{"on_primary", "onPrimary"},
	{"on_primary_container", "onPrimaryContainer"},
	{"on_secondary", "onSecondary"},
	{"on_secondary_container", "onSecondaryContainer"},
	{"on_tertiary", "onTertiary"},
	{"on_tertiary_container", "onTertiaryContainer"},
	{"on_error", "onError"},
	{"on_error_container", "onErrorContainer"},
	{"shadow", "shadow"},
	{"scrim", "scrim"},
}
