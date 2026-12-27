// Tests of app/customization.py, translated in customization.go.

package app

import "testing"

func TestDefaultStreamVisibilityCallback(t *testing.T) {
	object := &RemoteObject{ObjectData: ObjectData{"type": "Note"}}
	tests := []struct {
		name string
		in   ObjectInfo
		want bool
	}{
		{"post of a followed actor", ObjectInfo{IsFromFollowing: true}, true},
		{"reply of a followed actor", ObjectInfo{IsReply: true, IsFromFollowing: true}, false},
		{"mention", ObjectInfo{IsReply: true, IsMention: true}, true},
		{"reply to a local object", ObjectInfo{IsReply: true, IsLocalReply: true}, true},
		{"post of another actor", ObjectInfo{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.in.RemoteObject = object
			if got := DefaultStreamVisibilityCallback(tt.in); got != tt.want {
				t.Errorf("want: DefaultStreamVisibilityCallback() returns %v; got: %v", tt.want, got)
			}
		})
	}
}
