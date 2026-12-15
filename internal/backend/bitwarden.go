package backend

// bitwardenKind is Bitwarden's SSH agent, which speaks the standard protocol.
func bitwardenKind() Kind {
	return Kind{
		Name:          "bitwarden",
		DefaultSocket: bitwardenSocket,
		New:           func(socket string) Backend { return Standard("bitwarden", socket) },
	}
}
