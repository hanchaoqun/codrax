package tracequery

import (
	"fmt"
	"strings"
)

// process_scope_identity.go — NS-COLL-1 (HMC-04.3 slice 1): process-scope
// admission by host identity.
//
// A trace_mark row carries two process ids: the row header's host TGID and
// the payload pid (Event.SpanPID). For a containerised process the payload
// pid lives in the container's pid namespace, so the same integer can also be
// the host TGID of an unrelated host process (Donghu: ueventd 461 vs the
// container system_server emitting B|461). Process membership therefore reads
// the host identity first:
//
//   - a row with a known host TGID belongs to process P only when that TGID
//     is P (the payload pid is identity only when it equals the row TGID, i.e.
//     one namespace) — a different host process whose payload pid happens to
//     be P is a namespace collision and is never admitted;
//   - a row whose host TGID is unknown keeps the payload pid as its only
//     process identity;
//   - a requested P that is no host TGID of this trace but is the payload pid
//     of exactly one host process (structural uniqueness over the same closed
//     B/E/C emission pairs LCK-2 uses, ns_span_derivation.go) resolves to that
//     host process, and only that host's rows carrying payload pid P are
//     admitted; two host processes sharing payload pid P are ambiguous and
//     admit nothing by payload.
//
// Every decision is an integer comparison over parsed row-header and payload
// fields; names never participate. Collisions, resolutions and ambiguity are
// disclosed as typed caveats on the result.
//
// The facts behind every decision ("P is a host TGID of this trace", "the
// B/E/C emission pairs carrying payload P come from exactly one host") are
// facts about the whole artifact, never about the slice a query happened to
// load: a windowed index carries only the window plus padding, so a host that
// runs only outside the window would vanish and its pid would flip to the
// container that reuses it (process_scope_identity_census.go). Every path
// resolves from whole-artifact facts: the full index from its own events, the
// windowed index from one streaming census per artifact generation, the
// streaming span locator from its own whole-file pass. When no whole-artifact
// facts can be obtained the request fails closed to the host basis and says
// that its facts cover only the loaded slice.

const (
	processScopeBasisHostTGID           = "host_tgid"
	processScopeBasisNamespacePID       = "namespace_pid_unique_emission_pair"
	processScopeBasisNamespaceAmbiguous = "namespace_pid_ambiguous"
)

// processScopeIdentity is the resolved process identity of one explicit
// process-scope request.
type processScopeIdentity struct {
	RequestedPID int
	// HostTGID is the host process whose rows are admitted. It equals
	// RequestedPID for the host basis.
	HostTGID int
	Basis    string
	// NamespaceHosts lists the host processes that emit payload pid
	// RequestedPID from another pid namespace (B/E/C emission pairs). For the
	// host basis every one of them is a collision; for the ambiguous basis
	// they are the competing owners.
	NamespaceHosts []int
	// ForeignRows counts trace_mark rows (any action) whose payload pid is
	// RequestedPID while their known host TGID is neither RequestedPID nor the
	// resolved host: rows that payload-pid admission would have mixed in.
	ForeignRows int
	// SliceOnly marks the fail-closed identity: whole-artifact facts were not
	// available, so RequestedPID is matched only as a host TGID (never
	// resolved as a namespace pid); NamespaceHosts / ForeignRows then describe
	// the loaded slice SliceRange only, and SliceReason is the typed reason
	// the whole-artifact facts were unavailable.
	SliceOnly   bool
	SliceRange  string
	SliceReason string
}

// authority is the typed membership basis this identity admits rows by.
func (id processScopeIdentity) authority() string {
	if id.SliceOnly {
		return processScopeBasisHostTGID + "_slice_only"
	}
	if id.Basis == "" {
		return processScopeBasisHostTGID
	}
	return id.Basis
}

// processScopeIdentityWithoutTrace is the identity available to callers that
// hold no trace context: the requested pid is taken as the host process id.
// It can only narrow (a foreign-namespace row is never admitted); it never
// resolves a container pid.
func processScopeIdentityWithoutTrace(pid int) processScopeIdentity {
	return processScopeIdentity{RequestedPID: pid, HostTGID: pid, Basis: processScopeBasisHostTGID}
}

// admits reports whether a row with the given host TGID and trace_mark payload
// pid belongs to the resolved process, with the typed membership source.
func (id processScopeIdentity) admits(rowTGID, payloadPID int) (string, bool) {
	if id.RequestedPID <= 0 {
		return "", false
	}
	if rowTGID > 0 {
		switch id.Basis {
		case processScopeBasisHostTGID:
			if rowTGID != id.RequestedPID {
				return "", false
			}
			if payloadPID > 0 && payloadPID == rowTGID {
				return "thread_tgid+trace_mark_span_pid", true
			}
			return "thread_tgid", true
		case processScopeBasisNamespacePID:
			if rowTGID == id.HostTGID && payloadPID == id.RequestedPID {
				return "trace_mark_span_pid", true
			}
			return "", false
		default:
			return "", false
		}
	}
	if payloadPID > 0 && payloadPID == id.RequestedPID {
		return "trace_mark_span_pid", true
	}
	return "", false
}

// caveat is the typed disclosure of a collision, a namespace resolution, an
// ambiguity or a slice-only (fail-closed) identity. Empty when the request
// named a host process with no collision.
func (id processScopeIdentity) caveat() string {
	if id.SliceOnly {
		out := fmt.Sprintf("process_scope_identity_slice_only=true; process_id=%d; whole-trace process identity facts are unavailable (%s), so the identity facts cover only the loaded slice %s and pid %d was matched only as a host process id; no namespace pid was resolved",
			id.RequestedPID, id.SliceReason, id.SliceRange, id.RequestedPID)
		if id.ForeignRows > 0 {
			out += fmt.Sprintf("; in the loaded slice foreign_host_tgids=%s foreign_rows=%d carry payload pid %d from another host process and were not admitted",
				joinThreadResolutionPIDs(id.NamespaceHosts), id.ForeignRows, id.RequestedPID)
		}
		return out
	}
	switch id.Basis {
	case processScopeBasisNamespacePID:
		resolved := fmt.Sprintf("process_scope_namespace_pid_resolved=true; requested_pid=%d host_tgid=%d; pid %d is not a host process id in this trace but is the trace-mark payload pid of exactly one host process, so only that host process's rows carrying payload pid %d are admitted",
			id.RequestedPID, id.HostTGID, id.RequestedPID, id.RequestedPID)
		if id.ForeignRows > 0 {
			var foreign []int
			for _, host := range id.NamespaceHosts {
				if host != id.HostTGID {
					foreign = append(foreign, host)
				}
			}
			resolved += fmt.Sprintf("; foreign_host_tgids=%s foreign_rows=%d in this trace carry the same payload pid from another host process and were not admitted",
				joinThreadResolutionPIDs(foreign), id.ForeignRows)
		}
		return resolved
	case processScopeBasisNamespaceAmbiguous:
		return fmt.Sprintf("process_scope_namespace_pid_ambiguous=true; requested_pid=%d host_tgids=%s; pid %d is not a host process id in this trace and is the trace-mark payload pid of more than one host process, so no row with a known host process is admitted by payload pid",
			id.RequestedPID, joinThreadResolutionPIDs(id.NamespaceHosts), id.RequestedPID)
	}
	if id.ForeignRows > 0 {
		return fmt.Sprintf("process_scope_namespace_collision=true; process_id=%d foreign_host_tgids=%s foreign_rows=%d; trace-mark rows in this trace whose payload pid equals %d but whose row-header host process differs belong to another pid namespace and were not admitted",
			id.RequestedPID, joinThreadResolutionPIDs(id.NamespaceHosts), id.ForeignRows, id.RequestedPID)
	}
	return ""
}

func processScopeIdentityCaveats(id processScopeIdentity) []string {
	if c := strings.TrimSpace(id.caveat()); c != "" {
		return []string{c}
	}
	return nil
}
