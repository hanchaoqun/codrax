package tracequery

import (
	"fmt"
	"sort"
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

// caveat is the typed disclosure of a collision, a namespace resolution or an
// ambiguity. Empty when the request named a host process with no collision.
func (id processScopeIdentity) caveat() string {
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
			resolved += fmt.Sprintf("; foreign_host_tgids=%s foreign_rows=%d carry the same payload pid from another host process and were not admitted",
				joinThreadResolutionPIDs(foreign), id.ForeignRows)
		}
		return resolved
	case processScopeBasisNamespaceAmbiguous:
		return fmt.Sprintf("process_scope_namespace_pid_ambiguous=true; requested_pid=%d host_tgids=%s; pid %d is not a host process id in this trace and is the trace-mark payload pid of more than one host process, so no row with a known host process is admitted by payload pid",
			id.RequestedPID, joinThreadResolutionPIDs(id.NamespaceHosts), id.RequestedPID)
	}
	if id.ForeignRows > 0 {
		return fmt.Sprintf("process_scope_namespace_collision=true; process_id=%d foreign_host_tgids=%s foreign_rows=%d; trace-mark rows whose payload pid equals %d but whose row-header host process differs belong to another pid namespace and were not admitted",
			id.RequestedPID, joinThreadResolutionPIDs(id.NamespaceHosts), id.ForeignRows, id.RequestedPID)
	}
	return ""
}

// processScopeFacts accumulates, in one pass over parsed events, the facts
// the resolution needs: whether the requested pid is a host TGID of this
// trace, which host processes emit it as a payload pid from another
// namespace, and how many foreign rows carry it. The indexed and streaming
// paths share it, so both resolve identically.
type processScopeFacts struct {
	pid         int
	hostPresent bool
	nsHosts     map[int]bool
	foreignHost map[int]int
}

func newProcessScopeFacts(pid int) *processScopeFacts {
	return &processScopeFacts{pid: pid, nsHosts: map[int]bool{}, foreignHost: map[int]int{}}
}

func (f *processScopeFacts) observe(ev Event) {
	if f == nil || f.pid <= 0 {
		return
	}
	if ev.TGID == f.pid {
		f.hostPresent = true
	}
	if ev.Type != EventTraceMark || ev.TGID <= 0 || ev.TGID == f.pid {
		return
	}
	payloadPID := ev.SpanPID
	if ev.SpanAction == "C" {
		sample := parseTraceCounterSample(ev)
		if !sample.identityOK || !sample.numericValid {
			return
		}
		payloadPID = sample.ownerPID
	}
	if payloadPID != f.pid {
		return
	}
	f.foreignHost[ev.TGID]++
	switch ev.SpanAction {
	case "B", "E", "C":
		// The closed emission-pair action set of LCK-2: async S/F payload
		// subjects never establish a process mapping.
		f.nsHosts[ev.TGID] = true
	}
}

func (f *processScopeFacts) identity() processScopeIdentity {
	if f == nil {
		return processScopeIdentity{}
	}
	id := processScopeIdentityWithoutTrace(f.pid)
	for host := range f.nsHosts {
		id.NamespaceHosts = append(id.NamespaceHosts, host)
	}
	sort.Ints(id.NamespaceHosts)
	if !f.hostPresent {
		switch len(id.NamespaceHosts) {
		case 1:
			id.Basis = processScopeBasisNamespacePID
			id.HostTGID = id.NamespaceHosts[0]
		case 0:
		default:
			id.Basis = processScopeBasisNamespaceAmbiguous
			id.HostTGID = 0
		}
	}
	for host, rows := range f.foreignHost {
		if id.Basis == processScopeBasisNamespacePID && host == id.HostTGID {
			continue
		}
		id.ForeignRows += rows
		if !f.nsHosts[host] {
			id.NamespaceHosts = append(id.NamespaceHosts, host)
		}
	}
	sort.Ints(id.NamespaceHosts)
	return id
}

// resolveProcessScopeIdentity resolves an explicit process-scope pid against
// one index: one pass over the loaded events (process-scope requests only).
func resolveProcessScopeIdentity(idx *Index, pid int) processScopeIdentity {
	if idx == nil || pid <= 0 {
		return processScopeIdentityWithoutTrace(pid)
	}
	facts := newProcessScopeFacts(pid)
	for i := range idx.Events {
		facts.observe(idx.Events[i])
	}
	return facts.identity()
}

func processScopeIdentityCaveats(id processScopeIdentity) []string {
	if c := strings.TrimSpace(id.caveat()); c != "" {
		return []string{c}
	}
	return nil
}
