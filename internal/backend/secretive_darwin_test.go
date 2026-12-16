package backend

import "testing"

func TestSecretiveDefaultSocket(t *testing.T) {
	b, err := Open("secretive", "", "/home/me")
	want := "/home/me/Library/Containers/com.maxgoedjen.Secretive.SecretAgent/Data/socket.ssh"
	if err != nil || b.Socket() != want {
		t.Fatalf("got %v, %v", b, err)
	}
}
