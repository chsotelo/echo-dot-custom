// Package machines turns `dm ls` into one spoken sentence.
package machines

import (
	"fmt"
	"strings"
)

type Device struct {
	Name, Kind, Seen, Tunnel string
}

// Parse reads the fixed-width table `dm ls` prints, slicing by header column positions
// because cells such as "37s ago" contain spaces.
func Parse(out string) []Device {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		return nil
	}
	h := lines[0]
	col := func(name string) int { return strings.Index(h, name) }
	cols := []int{col("NAME"), col("KIND"), col("WG-IP"), col("PORT"), col("WG-SEEN"), col("TUNNEL"), col("COLOR")}
	for _, c := range cols {
		if c < 0 {
			return nil
		}
	}
	cell := func(line string, i int) string {
		start := cols[i]
		if start >= len(line) {
			return ""
		}
		end := len(line)
		if i+1 < len(cols) && cols[i+1] < end {
			end = cols[i+1]
		}
		return strings.TrimSpace(line[start:end])
	}
	var ds []Device
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ds = append(ds, Device{Name: cell(l, 0), Kind: cell(l, 1), Seen: cell(l, 4), Tunnel: cell(l, 5)})
	}
	return ds
}

var units = map[byte][2]string{
	's': {"segundo", "segundos"}, 'm': {"minuto", "minutos"},
	'h': {"hora", "horas"}, 'd': {"día", "días"},
}

// ago turns "37s ago" into "hace 37 segundos".
func ago(s string) string {
	s = strings.TrimSpace(strings.TrimSuffix(s, "ago"))
	if len(s) < 2 {
		return s
	}
	n, u := s[:len(s)-1], s[len(s)-1]
	w, ok := units[u]
	if !ok {
		return s
	}
	if n == "1" {
		return "hace 1 " + w[0]
	}
	return "hace " + n + " " + w[1]
}

// Speech summarizes machines (up or down) and phones (last seen).
func Speech(ds []Device) string {
	if len(ds) == 0 {
		return "No pude leer el estado de las máquinas."
	}
	var up, down, phones []string
	for _, d := range ds {
		switch d.Kind {
		case "machine":
			if d.Tunnel == "up" {
				up = append(up, d.Name)
			} else {
				down = append(down, d.Name)
			}
		case "phone":
			if d.Seen != "" && d.Seen != "-" {
				phones = append(phones, fmt.Sprintf("%s visto %s", d.Name, ago(d.Seen)))
			}
		}
	}
	var parts []string
	if len(up) > 0 {
		parts = append(parts, "Conectadas: "+join(up)+".")
	}
	if len(down) > 0 {
		parts = append(parts, "Apagadas o sin conexión: "+join(down)+".")
	}
	if len(phones) > 0 {
		parts = append(parts, "Teléfonos: "+join(phones)+".")
	}
	return strings.Join(parts, " ")
}

func join(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " y " + xs[len(xs)-1]
}
