package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image/png"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	strict "sigs.k8s.io/json"
)

var customThemeID = regexp.MustCompile(`^custom-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func appearanceName(s string) (string, error) {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError || r == '<' || r == '>' || r == '\u2028' || r == '\u2029' {
			return "", kube.E(400, "Use plain text without markup, control characters or direction overrides.")
		}
	}
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 40 {
		return "", kube.E(400, "Use a name between 1 and 40 characters.")
	}
	return s, nil
}

func relativeLuminance(hexColor string) float64 {
	rgb, _ := hex.DecodeString(hexColor[1:])
	linear := func(c byte) float64 {
		v := float64(c) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(rgb[0]) + 0.7152*linear(rgb[1]) + 0.0722*linear(rgb[2])
}
func colorContrast(a, b float64) float64 { return (max(a, b) + 0.05) / (min(a, b) + 0.05) }

func validateColors(c *client.ThemeColors, mode string) error {
	for _, field := range []*string{&c.Accent, &c.Nav, &c.Button, &c.Panel} {
		if len(*field) != 7 || (*field)[0] != '#' {
			return kube.E(400, "Supply all four colors in each mode as #RRGGBB.")
		}
		if _, err := hex.DecodeString((*field)[1:]); err != nil {
			return kube.E(400, "Use #RRGGBB hex colors.")
		}
		*field = strings.ToUpper(*field)
	}
	panel := relativeLuminance(c.Panel)
	if (mode == "Light" && panel < 0.7) || (mode == "Dark" && panel > 0.08) {
		return kube.E(400, "Use a lighter panel in light mode and a darker panel in dark mode.")
	}
	button := relativeLuminance(c.Button)
	for _, pair := range []struct {
		role  string
		ratio float64
	}{
		{"accent on panel", colorContrast(relativeLuminance(c.Accent), panel)},
		{"white text on navigation", colorContrast(1, relativeLuminance(c.Nav))},
		{"button label", max(colorContrast(1, button), colorContrast(0, button))},
	} {
		if pair.ratio < 4.5 {
			return kube.E(400, fmt.Sprintf("%s mode %s contrast is %.2f:1. Increase it to at least 4.5:1.", mode, pair.role, pair.ratio))
		}
	}
	return nil
}

func normalizeAppearance(c *client.AppearanceConfig) error {
	if c.Themes == nil || len(c.Themes) > 20 || len(c.Approved) == 0 || len(c.Approved) > len(appearancePresets)+20 || !slices.Contains(c.Approved, c.DefaultId) {
		return kube.E(400, "Choose an approved default and keep at most 20 custom themes.")
	}
	name, err := appearanceName(c.Name)
	if err != nil {
		return err
	}
	c.Name = name
	ids, names := map[string]bool{}, map[string]bool{}
	for _, p := range appearancePresets {
		ids[p.Id] = true
		names[strings.ToLower(p.Name)] = true
	}
	for i := range c.Themes {
		theme := &c.Themes[i]
		if !customThemeID.MatchString(theme.Id) || ids[theme.Id] || !isPreset(theme.Base) {
			return kube.E(400, "Use a unique custom theme ID and start from a built-in preset.")
		}
		ids[theme.Id] = true
		theme.Name, err = appearanceName(theme.Name)
		if err != nil {
			return err
		}
		if names[strings.ToLower(theme.Name)] {
			return kube.E(400, "Choose a different name for each theme.")
		}
		names[strings.ToLower(theme.Name)] = true
		if err = validateColors(&theme.Light, "Light"); err != nil {
			return err
		}
		if err = validateColors(&theme.Dark, "Dark"); err != nil {
			return err
		}
	}
	for _, id := range c.Approved {
		if !ids[id] {
			return kube.E(400, "Approved themes must exist and appear only once.")
		}
		delete(ids, id)
	}
	if c.Logo, err = normalizeBrandPNG(c.Logo, false); err != nil {
		return err
	}
	c.Icon, err = normalizeBrandPNG(c.Icon, true)
	return err
}

func normalizeBrandPNG(s string, icon bool) (string, error) {
	if s == "" {
		return "", nil
	}
	limit, maxSide := 256<<10, 512
	invalid := kube.E(400, "Use a static PNG logo up to 512 × 512 pixels and 256 KiB.")
	if icon {
		limit, maxSide = 64<<10, 256
		invalid = kube.E(400, "Use a static square PNG icon from 32 to 256 pixels and up to 64 KiB.")
	}
	if len(s) > base64.StdEncoding.EncodedLen(limit) || strings.ContainsAny(s, "\n\r") {
		return "", invalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(raw) > limit {
		return "", invalid
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > maxSide || cfg.Height > maxSide || (icon && (cfg.Width != cfg.Height || cfg.Width < 32)) {
		return "", invalid
	}
	// The PNG decoder silently ignores animation chunks. Inspect chunk
	// headers only so a coincidental byte sequence in compressed pixels is safe.
	for rest := raw[8:]; len(rest) != 0; {
		if len(rest) < 12 {
			return "", invalid
		}
		n := int64(binary.BigEndian.Uint32(rest)) + 12
		if n > int64(len(rest)) {
			return "", invalid
		}
		switch string(rest[4:8]) {
		case "acTL", "fcTL", "fdAT":
			return "", invalid
		}
		rest = rest[n:]
	}
	reader := bytes.NewReader(raw)
	pixels, err := png.Decode(reader)
	if err != nil || reader.Len() != 0 {
		return "", invalid
	}
	var out bytes.Buffer
	if png.Encode(&out, pixels) != nil || out.Len() > limit {
		return "", invalid
	}
	return base64.StdEncoding.EncodeToString(out.Bytes()), nil
}

func validThemeGeneration(s string) bool {
	if s == "" || s == "0" {
		return true
	}
	_, err := hex.DecodeString(s)
	return len(s) == 32 && err == nil
}

// Require the same canonical record that publication would have produced.
// This also prevents a valid image carrying metadata from bypassing upload
// normalization on restore.
func validAppearanceArchive(raw []byte) bool {
	var a appearanceRecord
	if problems, err := strict.UnmarshalStrict(raw, &a); err != nil || len(problems) > 0 || a.Version != 1 || len(a.Revision) != 32 || !validThemeGeneration(a.Revision) || len(a.Generations) != len(a.Approved) {
		return false
	}
	normalized := a.AppearanceConfig
	normalized.Themes = slices.Clone(a.Themes)
	if normalizeAppearance(&normalized) != nil || len(changedAppearance(a.AppearanceConfig, normalized)) != 0 {
		return false
	}
	for _, id := range a.Approved {
		if g := a.Generations[id]; g == "" || !validThemeGeneration(g) {
			return false
		}
	}
	seen := map[string]bool{}
	for _, theme := range a.Themes {
		seen[theme.Id] = true
	}
	for _, id := range a.Retired {
		if !customThemeID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
