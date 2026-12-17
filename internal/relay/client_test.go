package relay

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fake struct {
	items []Item
	acks  []string
	reply []string
}

func (f *fake) Next(context.Context, int) (Item, error) {
	if len(f.items) == 0 {
		return Item{}, errors.New("stop")
	}
	i := f.items[0]
	f.items = f.items[1:]
	return i, nil
}
func (f *fake) Ack(_ context.Context, id string) error { f.acks = append(f.acks, id); return nil }
func (f *fake) Reply(_ context.Context, id string, _ any, err error) error {
	if err != nil {
		f.reply = append(f.reply, id+":error")
	} else {
		f.reply = append(f.reply, id+":ok")
	}
	return nil
}

func TestRunClaimsDispatchesAndReplies(t *testing.T) {
	f := &fake{items: []Item{{MessageID: "m1", Kind: "call"}}}
	err := Run(context.Background(), f, func(context.Context, Item) (any, error) {
		return map[string]string{"ok": "yes"}, nil
	})
	if err == nil || err.Error() != "relay inbox: stop" {
		t.Fatalf("run error = %v", err)
	}
	if !reflect.DeepEqual(f.acks, []string{"m1"}) {
		t.Fatalf("acks = %#v", f.acks)
	}
	if !reflect.DeepEqual(f.reply, []string{"m1:ok"}) {
		t.Fatalf("replies = %#v", f.reply)
	}
}

func TestRunRepliesDispatchError(t *testing.T) {
	f := &fake{items: []Item{{MessageID: "m2", Kind: "webhook"}}}
	err := Run(context.Background(), f, func(context.Context, Item) (any, error) { return nil, errors.New("bad item") })
	if err == nil || err.Error() != "relay inbox: stop" {
		t.Fatalf("run error = %v", err)
	}
	if !reflect.DeepEqual(f.reply, []string{"m2:error"}) {
		t.Fatalf("replies = %#v", f.reply)
	}
}
