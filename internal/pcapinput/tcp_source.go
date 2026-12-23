package pcapinput

import "github.com/hanchaoqun/codrax/internal/filegeneration"

// Keep every TCP view on the generation held by scan, even after the path
// is replaced. The token is a cache identity, not proof of freshness:
// ValidateCurrentSource still checks both the public payload and the file.
func tcpSourceVersionToken(source filegeneration.Identity) string {
	if !source.Initialized() {
		return ""
	}
	return source.CacheToken()
}

func (r TCPHandshakesResult) SourceVersionToken() string {
	return tcpSourceVersionToken(r.sourceIdentity)
}

func (r TCPFirstByteResult) SourceVersionToken() string {
	return tcpSourceVersionToken(r.sourceIdentity)
}

func (r TCPLateStartsResult) SourceVersionToken() string {
	return tcpSourceVersionToken(r.sourceIdentity)
}

func (r TCPOverlapsResult) SourceVersionToken() string {
	return tcpSourceVersionToken(r.sourceIdentity)
}

func (r TCPThroughputResult) SourceVersionToken() string {
	return tcpSourceVersionToken(r.sourceIdentity)
}
