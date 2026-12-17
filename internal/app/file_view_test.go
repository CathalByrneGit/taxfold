package app

import "testing"

func TestOpenFile(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "date,asset,side,quantity,total_eur\n2026-01-10,ACME,buy,10,1000.00\n2026-02-10,ACME,sell,5,700.00\n"
	if _, err := a.Import("trades.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	hash := a.S.Files()[0].Hash
	v, err := a.OpenFile(hash)
	if err != nil {
		t.Fatal(err)
	}
	if v.File.Name != "trades.csv" || len(v.Header) != 5 || v.TotalRows != 2 || len(v.Trades) != 2 || v.Records == nil {
		t.Fatalf("view = %+v", v)
	}
	for _, bad := range []string{"", "../../etc/passwd", "zzzz"} {
		if _, err := a.OpenFile(bad); err == nil {
			t.Errorf("opened %q", bad)
		}
	}
}
