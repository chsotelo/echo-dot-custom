package machines

import "testing"

const sample = `NAME             KIND    WG-IP        PORT   WG-SEEN    TUNNEL COLOR VERSION  ENROLLED
tablet           phone   10.73.0.3    -      2d ago     -      -     -        2026-10-21T12:02Z from 203.0.113.1
mac              machine 10.73.0.2    :2202  37s ago    up     22    0.16.3   2026-10-21T12:46Z from 203.0.113.1
laptop           machine 10.73.0.4    :2204  43s ago    up     24    0.16.3   2026-10-24T20:21Z from 203.0.113.1
celular          phone   10.73.0.5    -      1m ago     -      -     -        2026-11-13T18:03Z from 203.0.113.1
pc               machine 10.73.0.6    :2206  3d ago     DOWN   88    0.16.3   2026-11-29T01:44Z from 203.0.113.2
`

func TestParseAndSpeech(t *testing.T) {
	ds := Parse(sample)
	if len(ds) != 5 {
		t.Fatalf("got %d devices", len(ds))
	}
	if ds[1].Name != "mac" || ds[1].Seen != "37s ago" || ds[1].Tunnel != "up" {
		t.Errorf("mac parsed as %+v", ds[1])
	}
	got := Speech(ds)
	want := "Conectadas: mac y laptop. Apagadas o sin conexión: pc. Teléfonos: tablet visto hace 2 días y celular visto hace 1 minuto."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestParseGarbage(t *testing.T) {
	if ds := Parse("error: hub unreachable"); ds != nil {
		t.Errorf("got %+v", ds)
	}
	if s := Speech(nil); s == "" {
		t.Error("empty speech")
	}
}
