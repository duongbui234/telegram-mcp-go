package gate

import (
	"testing"

	"github.com/gotd/td/constant"
)

func TestPolicy(t *testing.T) {
	t.Parallel()
	var channel constant.TDLibPeerID
	channel.Channel(42)
	if id, ok := Marked("-1000000000042"); !ok || id != channel {
		t.Fatal(id)
	}
	p, err := Parse("-1000000000042:9,@News:8,12", "@blocked", "13")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []constant.TDLibPeerID{42, -42, channel} {
		if _, err := p.check(id, "", 0, Read); err == nil {
			t.Fatal(id)
		}
		if _, err := p.check(id, "", 9, Read); (id == channel) != (err == nil) {
			t.Fatal(id)
		}
	}
	if _, err := p.check(channel, "NEWS", 8, Read); err != nil {
		t.Fatal(err)
	}
	if _, err := p.check(12, "blocked", 0, Read); err == nil {
		t.Fatal("blocked read")
	}
	if omit, err := p.check(12, "blocked", 0, Write); !omit || err != nil {
		t.Fatal("blocked write response")
	}
	if _, err := p.check(12, "", 0, Status); err == nil {
		t.Fatal("read status")
	}
	for _, bad := range []string{"0", "1:0", "@", "42,", "-1000000000000"} {
		if _, err := Parse(bad, "", ""); err == nil {
			t.Error(bad)
		}
	}
	if _, err := Parse("", "", "@news"); err == nil {
		t.Fatal("numeric only")
	}
}
