package transfer

import "testing"

func FuzzParseFtc(f *testing.F) {
	f.Add([]byte("ac=send;id=x"))
	f.Add([]byte("ac=file;id=s;fid=f;n=L3RtcC94;st=T0s="))
	f.Add([]byte("ac=data;zip=zlib;tt=rsync;q=2;mod=-1;prm=420;sz=3;d=AQID;pr=p1"))
	f.Add([]byte("garbage"))
	f.Fuzz(func(t *testing.T, payload []byte) {
		cmd, ok := parseFtc(payload)
		if !ok {
			return
		}
		raw := cmd.serialize()
		body := raw[len(oscPrefix)+1 : len(raw)-len(oscSuffix)]
		parsed, ok := parseFtc(body)
		if !ok {
			t.Fatalf("serialized command did not parse back: %q", raw)
		}
		if parsed.action != cmd.action || parsed.id != cmd.id || parsed.fileID != cmd.fileID {
			t.Fatalf("round trip mismatch: %+v vs %+v", parsed, cmd)
		}
	})
}

func FuzzTransfersHandle(f *testing.F) {
	f.Add([]byte("ac=send;id=s1"))
	f.Add([]byte("ac=receive;id=r1;sz=0"))
	f.Add([]byte("ac=file;id=s1;fid=f1;n=L3RtcC94"))
	f.Add([]byte("ac=cancel;id=s1"))
	f.Fuzz(func(t *testing.T, payload []byte) {
		tr := New()
		tr.SetHomeDir(t.TempDir())
		actions := tr.Handle(payload)
		for _, action := range actions {
			if done, ok := action.(TransferDone); ok {
				_ = tr.Permit(done.ID, false)
			}
		}
		_ = tr.Poll()
		tr.Reset()
	})
}

func FuzzZlibDecompressor(f *testing.F) {
	f.Add([]byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})
	f.Add([]byte{0x78, 0x9c, 0x00, 0x01, 0x02})
	f.Fuzz(func(t *testing.T, compressed []byte) {
		d := newZlibDecompressor()
		defer d.Close()
		_ = d.decompress(compressed, true, func([]byte) error { return nil })
	})
}
