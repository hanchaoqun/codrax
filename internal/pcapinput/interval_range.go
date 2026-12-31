package pcapinput

// IntervalRange describes a single measured column of the final ordered
// scan, not the retained prefix. A zero tick is a measurement; Count == 0
// means neither endpoint exists. Keep the earliest witness on ties.
type IntervalRange struct {
	Count    uint64
	Min, Max IntervalWitness
}

type IntervalWitness struct {
	Ticks  uint64 // native capture units
	Record uint64 // one-based packet identifying the observation
	Index  int    // full roster position, NOT necessarily a retained row
}

func (r *IntervalRange) observe(index int, record, ticks uint64) {
	w := IntervalWitness{Ticks: ticks, Record: record, Index: index}
	if r.Count == 0 || ticks < r.Min.Ticks {
		r.Min = w
	}
	if r.Count == 0 || ticks > r.Max.Ticks {
		r.Max = w
	}
	r.Count++
}

// Return value copies of the live scanner's aggregates. The wire DTO and
// its roster digest stay unchanged; JSON replay carries no scan authority.
func (r TCPHandshakesResult) IntervalRanges() (synToReply, replyToAck, total IntervalRange) {
	return r.synToReply, r.replyToAck, r.total
}

func (r TCPFirstByteResult) IntervalRanges() (firstReverse, streamStart IntervalRange) {
	return r.firstReverse, r.streamStart
}

func (r TCPOverlapsResult) IntervalRange() IntervalRange {
	return r.elapsed
}
