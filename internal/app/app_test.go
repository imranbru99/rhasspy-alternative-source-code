package app

import "testing"

func TestSpeech(t *testing.T) {
	if s := Speech("{room} is at {level} percent{x}.", map[string]string{"room": "élan", "level": "40"}); s != "Élan is at 40 percent." {
		t.Error(s)
	}
}

func TestPairs(t *testing.T) {
	m, err := pairs(" room = living room,state=on, ")
	if err != nil || m["room"] != "living room" || m["state"] != "on" || len(m) != 2 {
		t.Error(m, err)
	}
	if _, err := pairs("room"); err == nil {
		t.Error("accepted")
	}
}
