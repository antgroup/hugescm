package procosta

import "testing"

func TestParseLsofListeners(t *testing.T) {
	data := []byte("p100\ncnode\nn*:3000\nn127.0.0.1:8081\np200\ncpython3\nn[::1]:9000\n")
	pids := map[int]bool{100: true}
	ports := parseLsofListeners(data, pids)
	if len(ports) != 2 {
		t.Fatalf("ports=%+v", ports)
	}
	if ports[0].Port != 3000 || ports[0].Address != "0.0.0.0" || ports[0].Pid != 100 || ports[0].Program != "node" {
		t.Fatalf("first=%+v", ports[0])
	}
	if ports[1].Port != 8081 || ports[1].Address != "127.0.0.1" || ports[1].Protocol != "tcp" {
		t.Fatalf("second=%+v", ports[1])
	}
}
