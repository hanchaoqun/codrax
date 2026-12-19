// Package traceinput prepares complete physical trace attachments at product
// boundaries. Preparation preserves each native reader's physical query domain.
package traceinput

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/filegeneration"
	"github.com/hanchaoqun/codrax/internal/hitraceconv"
	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/tracebundle"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

const defaultPreviewBytes = 2 << 20

type Options struct {
	InputPath             string
	ArchiveMember         string
	RuntimeAnchor         string
	RuntimeAnchorFallback string
	PreviewBytes          int
	Progress              hitraceconv.ProgressFunc
	// Only BeginStream can provide these: its original, EOF receipt and
	// converted outputs share one held-directory rollback authority.
	streamDirectory        *managedDirectory
	streamReceiptPath      string
	streamReceiptID        filegeneration.Identity
	streamSourceGeneration string
}

// Error describes a preparation boundary failure, not a decoder capability.
// Converter errors are preserved as causes rather than reclassified as text.
type Error struct {
	Code string
	Path string
	Err  error
}

func (e *Error) Error() string { return fmt.Sprintf("prepare trace %q: %s: %v", e.Path, e.Code, e.Err) }
func (e *Error) Unwrap() error { return e.Err }

type converter func(context.Context, hitraceconv.Options) (hitraceconv.Result, error)

// Prepare never truncates conversion or query material. PreviewBytes is a cap
// on the entire model envelope, including its source and truncation headers.
func Prepare(ctx context.Context, opts Options) (*attachment.TraceMaterial, error) {
	return prepare(ctx, opts, hitraceconv.PrepareFile)
}

func prepare(ctx context.Context, opts Options, convert converter) (*attachment.TraceMaterial, error) {
	pending, err := begin(ctx, opts, convert)
	if err != nil {
		return nil, err
	}
	return pending.Commit(ctx)
}

// retain must be non-nil. It receives ownership only after all preparation and
// source-close checks succeed. The caller must then commit or discard it.
func prepareWithOwnership(ctx context.Context, opts Options, convert converter, retain func(*managedDirectory)) (material *attachment.TraceMaterial, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.PreviewBytes < 0 {
		return nil, fmt.Errorf("trace preview limit is negative")
	}
	if opts.PreviewBytes == 0 {
		opts.PreviewBytes = defaultPreviewBytes
	}
	if err := attachment.ValidateSourceLabel(opts.InputPath); err != nil {
		return nil, err
	}
	if opts.ArchiveMember != "" {
		if err := attachment.ValidateTraceArchiveMember(opts.ArchiveMember); err != nil {
			return nil, &Error{Code: "archive_member_invalid", Path: opts.InputPath, Err: err}
		}
	}
	source, err := filepath.Abs(opts.InputPath)
	if err != nil {
		return nil, err
	}
	source = filepath.Clean(source)
	started := time.Now()
	held, original, err := filegeneration.OpenRegularReadOnly(source)
	if err != nil {
		return nil, err
	}
	owned := opts.streamDirectory
	sourceFormat, queryFormat := "", "text"
	var probeElapsed, conversionElapsed time.Duration
	if logging.IsDebug() {
		defer func() {
			queryID := ""
			previewBytes := 0
			if material != nil {
				queryID = logging.TraceTimingAttachment(material.QueryPath())
				previewBytes = len(material.Preview())
			}
			logging.TraceTiming(ctx, "phase=prepare attachment=%q query_attachment=%q format=%q query_format=%q physical_bytes=%d preview_bytes=%d probe_elapsed=%s convert_elapsed=%s success=%t elapsed=%s",
				logging.TraceTimingAttachment(source), queryID, sourceFormat, queryFormat, original.Size(), previewBytes,
				probeElapsed, conversionElapsed, err == nil, time.Since(started))
		}()
	}
	defer func() {
		// A source replacement dominates any provisional format verdict.
		if identityErr := validateHeld(source, held, original); identityErr != nil {
			err = identityErr
		}
		err = errors.Join(err, ctx.Err(), held.Close())
		if err == nil {
			material, err = material.WithDisplayFormats(ctx, sourceFormat, queryFormat)
		}
		if err == nil {
			retain(owned)
			return
		}
		material = nil
		if owned != nil {
			err = errors.Join(err, owned.cleanup())
		}
	}()
	if opts.streamSourceGeneration != "" && original.CacheToken() != opts.streamSourceGeneration {
		return nil, fmt.Errorf("sealed trace stream changed before preparation: %q", source)
	}
	probeSize := original.Size()
	if probeSize > attachment.TextProbeBytes {
		probeSize = attachment.TextProbeBytes
	}
	probe := make([]byte, int(probeSize))
	probeStarted := time.Now()
	if _, err := io.ReadFull(io.NewSectionReader(held, 0, probeSize), probe); err != nil {
		return nil, err
	}
	probeElapsed = time.Since(probeStarted)
	kind, binary := binaryCandidate(probe)
	sourceFormat = kind
	if !binary {
		sourceFormat = "text"
	}
	if opts.ArchiveMember != "" && kind != string(attachment.BinaryTraceFormatZIP) {
		return nil, &Error{Code: "archive_member_requires_zip", Path: source, Err: fmt.Errorf("archive member selection requires the original ZIP file")}
	}
	existingDB := kind == string(attachment.BinaryTraceFormatSQLite)
	bindings := map[string]filegeneration.Identity{source: original}
	if opts.streamReceiptPath != "" {
		bindings[opts.streamReceiptPath] = opts.streamReceiptID
	}
	if pcapinput.HasMagic(probe) {
		sourceFormat, queryFormat = "pcap", "pcap"
		h, err := pcapinput.ParseHeader(probe)
		if err != nil {
			return nil, &Error{Code: "packet_capture_header_invalid", Path: source, Err: err}
		}
		preview, err := packetPreparationPreview(source, original.Size(), h, opts.PreviewBytes)
		if err != nil {
			return nil, &Error{Code: "packet_capture_preview_budget", Path: source, Err: err}
		}
		return attachment.BindTraceMaterialForQueryDomain(source, source, preview, bindings, attachment.TraceQueryDomainPacketCapture)
	}
	if !binary {
		preview, complete, err := previewFromHeld(ctx, source, source, held, original, opts.PreviewBytes, "")
		if err != nil {
			return nil, err
		}
		// Existing bundles remain text inputs, but their entire admitted child
		// universe must be pinned, not just the visible JSON prefix.
		if strings.HasSuffix(strings.ToLower(source), ".tracebundle.json") {
			complete = false
			if err := bindBundle(ctx, source, bindings); err != nil {
				return nil, err
			}
			sourceFormat, queryFormat = "tracebundle", "tracebundle"
		}
		return bind(ctx, source, source, preview, bindings, complete && opts.streamReceiptPath == "")
	}
	// Reject an oversized gzip before hashing the entire original. The
	// transport enforces the same bound again on its own held source.
	if kind == string(attachment.BinaryTraceFormatGZIP) && original.Size() > hitraceconv.MaxGzipTraceInputBytes {
		return nil, &Error{Code: "gzip_transport_failed", Path: source, Err: &hitraceconv.GzipTextTransportError{
			Code:  hitraceconv.GzipTextCodeResourceLimit,
			Cause: fmt.Errorf("compressed trace exceeds %d-byte input budget", hitraceconv.MaxGzipTraceInputBytes),
		}}
	}
	_, sourceSHA, measured, err := tracebundle.MeasureFile(ctx, held)
	if err != nil {
		return nil, err
	}
	if !original.SameVersion(measured) {
		return nil, fmt.Errorf("trace source changed before conversion: %q", source)
	}
	if err := validateHeld(source, held, original); err != nil {
		return nil, err
	}
	if owned == nil {
		owned, err = newManagedDirectory(opts.RuntimeAnchor, opts.RuntimeAnchorFallback)
		if err != nil {
			return nil, err
		}
	}
	directPerf := kind == string(attachment.BinaryTraceFormatLinuxPerf) || kind == "simpleperf_report_sample_proto"
	if opts.Progress != nil {
		opts.Progress(hitraceconv.ProgressEvent{
			Stage: "trace_prepare", Status: hitraceconv.ProgressStatusStarted,
			Message: "converting complete trace capture", Path: source,
			OutputPath: filepath.Join(owned.path, "capture.systrace"), BytesTotal: original.Size(),
		})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	convertOptions := hitraceconv.Options{
		InputPath: source, OutputPath: filepath.Join(owned.path, "capture.systrace"),
		ArchiveMember: opts.ArchiveMember,
		TraceEngine:   "auto",
		// PrepareFile resolves container policy after decoding. Gzip alone
		// proves neither a scheduling body nor a direct-sample capture.
		KeepTraceDB:   !directPerf && kind != string(attachment.BinaryTraceFormatGZIP),
		RuntimeAnchor: opts.RuntimeAnchor, RuntimeAnchorFallback: opts.RuntimeAnchorFallback,
		Progress: opts.Progress,
	}
	var result hitraceconv.Result
	if existingDB {
		result, err = hitraceconv.PrepareExistingTraceDB(ctx, convertOptions)
	} else {
		conversionStarted := time.Now()
		result, err = convert(ctx, convertOptions)
		conversionElapsed = time.Since(conversionStarted)
	}
	if err != nil {
		return nil, &Error{Code: "conversion_failed", Path: source, Err: err}
	}
	if kind == string(attachment.BinaryTraceFormatZIP) {
		p := result.ArchiveProvenance
		if p == nil || p.ArchiveBytes != original.Size() || p.ArchiveSHA256 != sourceSHA ||
			(opts.ArchiveMember != "" && (p.Member != opts.ArchiveMember || p.Selection != "explicit_member")) {
			return nil, fmt.Errorf("archive selection receipt does not match the held original and requested member")
		}
	}
	transport := result.TextTransport
	archiveTransport := result.ArchiveTextTransport
	conversion := &result
	if kind == string(attachment.BinaryTraceFormatGZIP) && (transport != nil) == (result.GzipInputProvenance != nil) {
		return nil, fmt.Errorf("gzip preparation requires exactly one text or binary transport receipt: %q", source)
	}
	if transport != nil {
		if kind != string(attachment.BinaryTraceFormatGZIP) || transport.Profile != hitraceconv.GzipTextTransportProfile ||
			transport.SourceGeneration != original.CacheToken() || transport.SourceBytes != original.Size() || transport.SourceSHA256 != sourceSHA ||
			transport.SourcePath != source || transport.DecodedPath != convertOptions.OutputPath ||
			result.GzipInputProvenance != nil || archiveTransport != nil || result.BundlePath != "" || len(result.Artifacts) != 0 {
			return nil, fmt.Errorf("gzip text transport receipt does not match the held source/output: %q", source)
		}
		conversion = nil
	}
	if archiveTransport != nil {
		if kind != string(attachment.BinaryTraceFormatZIP) || archiveTransport.Profile != hitraceconv.ArchiveTextTransportProfile ||
			result.ArchiveProvenance == nil || archiveTransport.Archive != *result.ArchiveProvenance ||
			archiveTransport.SourcePath != source || archiveTransport.SourceGeneration != original.CacheToken() ||
			archiveTransport.Archive.ArchiveBytes != original.Size() || archiveTransport.Archive.ArchiveSHA256 != sourceSHA ||
			archiveTransport.DecodedPath != convertOptions.OutputPath || result.OutputPath != archiveTransport.DecodedPath ||
			archiveTransport.DecodedBytes != archiveTransport.Archive.MemberBytes || archiveTransport.DecodedSHA256 != archiveTransport.Archive.MemberSHA256 ||
			result.OutputBytes != archiveTransport.DecodedBytes || result.EventsWritten != 0 ||
			transport != nil || result.GzipInputProvenance != nil || result.ExistingTraceDBSource != nil || result.BundlePath != "" || len(result.Artifacts) != 0 ||
			len(result.TraceDecisions) != 0 || len(result.ProviderDecisions) != 0 || len(result.TraceCoverage) != 0 || len(result.TraceDBCoverage) != 0 {
			return nil, fmt.Errorf("archive text transport receipt does not match the held source/member/output: %q", source)
		}
		conversion = nil
	}
	if gzip := result.GzipInputProvenance; gzip != nil {
		if kind != string(attachment.BinaryTraceFormatGZIP) || tracebundle.ValidateGzipInputProvenance(gzip) != nil ||
			gzip.SourceGeneration != original.CacheToken() || gzip.SourceBytes != original.Size() || gzip.SourceSHA256 != sourceSHA {
			return nil, fmt.Errorf("gzip binary transport receipt does not match the held source: %q", source)
		}
	}
	if err := validatePreparedSQLiteReceipt(kind, source, original.Size(), sourceSHA, original.CacheToken(), result); err != nil {
		return nil, err
	}
	if existingDB && result.ExistingTraceDBSource != nil && result.ExistingTraceDBSource.WAL != nil && !result.ExistingTraceDBSource.WAL.Absent {
		wal := result.ExistingTraceDBSource.WAL
		if err := bindMeasuredFile(ctx, wal.Path, wal.Bytes, wal.SHA256, bindings); err != nil {
			return nil, err
		}
		if bindings[wal.Path].CacheToken() != wal.Generation {
			return nil, fmt.Errorf("SQLite WAL generation changed before binding")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := owned.validate(); err != nil {
		return nil, err
	}
	previewPath := hitraceconv.QueryReadySystracePath(result)
	if transport != nil {
		previewPath = transport.DecodedPath
		if err := bindMeasuredFile(ctx, previewPath, transport.DecodedBytes, transport.DecodedSHA256, bindings); err != nil {
			return nil, err
		}
		if transport.DecodedGeneration == "" || bindings[previewPath].CacheToken() != transport.DecodedGeneration {
			return nil, fmt.Errorf("gzip decoded generation changed before preparation binding: %q", previewPath)
		}
	}
	if archiveTransport != nil {
		previewPath = archiveTransport.DecodedPath
		if err := bindMeasuredFile(ctx, previewPath, archiveTransport.DecodedBytes, archiveTransport.DecodedSHA256, bindings); err != nil {
			return nil, err
		}
		if archiveTransport.DecodedGeneration == "" || bindings[previewPath].CacheToken() != archiveTransport.DecodedGeneration {
			return nil, fmt.Errorf("archive text generation changed before preparation binding: %q", previewPath)
		}
	}
	if previewPath == "" {
		previewPath = hitraceconv.QueryReadyPerfTracePath(result.Artifacts)
	}
	if previewPath == "" {
		return nil, &Error{Code: "no_query_ready_material", Path: source, Err: fmt.Errorf("conversion produced inventory only, without a receipt-approved queryable trace or sample artifact")}
	}
	queryPath := previewPath
	if result.BundlePath != "" {
		queryPath = result.BundlePath
		queryFormat = "tracebundle"
	}
	for _, artifact := range result.Artifacts {
		if err := bindArtifact(ctx, artifact, bindings); err != nil {
			return nil, err
		}
	}
	if result.BundlePath != "" {
		if err := bindBundle(ctx, result.BundlePath, bindings); err != nil {
			return nil, err
		}
	} else if err := tracequery.ValidateTraceInputPath(ctx, queryPath); err != nil {
		return nil, err
	}
	if _, ok := bindings[queryPath]; !ok {
		return nil, fmt.Errorf("query material has no prepared file binding: %q", queryPath)
	}
	receiptPath := filepath.Join(owned.path, "preparation.json")
	if err := writeReceipt(ctx, receiptPath, preparationReceipt{
		Version: "traceinput-v1", SourcePath: source, SourceKind: kind,
		SourceBytes: original.Size(), SourceSHA256: sourceSHA, SourceGeneration: original.CacheToken(),
		QueryPath: queryPath, PreviewPath: previewPath, Conversion: conversion, Transport: transport, ArchiveTransport: archiveTransport,
	}, bindings); err != nil {
		return nil, err
	}
	previewFile, previewID, err := filegeneration.OpenRegularReadOnly(previewPath)
	if err != nil {
		return nil, err
	}
	if prior, ok := bindings[previewPath]; !ok || !prior.SameVersion(previewID) {
		return nil, errors.Join(fmt.Errorf("converted preview generation changed"), previewFile.Close())
	}
	preview, _, previewErr := previewFromHeld(ctx, previewPath, queryPath, previewFile, previewID, opts.PreviewBytes, receiptPath)
	previewErr = errors.Join(previewErr, validateHeld(previewPath, previewFile, previewID), previewFile.Close())
	if previewErr != nil {
		return nil, previewErr
	}
	if err := owned.validate(); err != nil {
		return nil, err
	}
	if existingDB {
		material, err := attachment.BindTraceMaterialWithSourceCheck(source, queryPath, preview, bindings, func(checkCtx context.Context) error {
			return hitraceconv.ValidateExistingTraceDBReceipt(checkCtx, source, result.ExistingTraceDBSource)
		})
		if err != nil {
			return nil, err
		}
		material, err = bindQueryArtifacts(ctx, material)
		if err != nil {
			return nil, err
		}
		return material.WithSourceMetadata(ctx, result.SourceMetadataForQueryPath(queryPath))
	}
	material, err = bind(ctx, source, queryPath, preview, bindings, false)
	if err != nil {
		return nil, err
	}
	if result.ArchiveProvenance != nil {
		material, err = material.WithArchiveSelection(ctx, result.ArchiveProvenance.Member, opts.ArchiveMember != "")
		if err != nil {
			return nil, err
		}
	}
	// Coordinates for transformed members are in the decoded stream, not the
	// user-visible outer file. Publish original byte addresses only for the
	// directly read, generation-checked binary and its own raw output.
	if kind == string(attachment.BinaryTraceFormatLinuxPerf) && result.ArchiveProvenance == nil && result.GzipInputProvenance == nil {
		var rawArtifact *hitraceconv.Artifact
		for i := range result.Artifacts {
			a := &result.Artifacts[i]
			if a.Type == "perftrace" && a.Perf != nil && a.Perf.TraceQueryReady &&
				a.Perf.ProviderKind == "raw_fallback" && a.Perf.ProviderName == "codrax_raw_perfdata" &&
				a.Perf.InputFormat == kind && a.PerfTransform == nil {
				if rawArtifact != nil {
					// A direct one-provider capture must own one raw artifact.
					// Keep ambiguous material queryable without coordinate proof.
					rawArtifact = nil
					break
				}
				rawArtifact = a
			}
		}
		if rawArtifact != nil && rawArtifact.RawPerfRecordIndex() != nil {
			material, err = material.WithDirectRawPerfRecordBinding(ctx, rawArtifact.Path, sourceSHA, rawArtifact.RawPerfRecordIndex())
			if err != nil {
				return nil, err
			}
		}
	}
	return material.WithSourceMetadata(ctx, result.SourceMetadataForQueryPath(queryPath))
}

// These are candidate families only. Version, member, payload, endian and
// provider support are determined by the existing converter's strict intake.
func binaryCandidate(probe []byte) (string, bool) {
	if bytes.HasPrefix(probe, []byte("SIMPLEPERF")) {
		return "simpleperf_report_sample_proto", true
	}
	if bytes.HasPrefix(probe, []byte{0x49, 0xdf}) {
		return "openharmony_raw", true
	}
	format := attachment.KnownBinaryTraceFormat(probe)
	return string(format), format != attachment.BinaryTraceFormatUnknown
}

func bind(ctx context.Context, source, query, preview string, bindings map[string]filegeneration.Identity, completeText bool) (*attachment.TraceMaterial, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var material *attachment.TraceMaterial
	var err error
	if completeText && source == query {
		material, err = attachment.BindCompleteTextTraceMaterial(source, preview, bindings)
	} else {
		material, err = attachment.BindTraceMaterial(source, query, preview, bindings)
	}
	if err != nil {
		return nil, err
	}
	if err := material.Validate(ctx, preview); err != nil {
		return nil, err
	}
	return bindQueryArtifacts(ctx, material)
}

// Preparation facts and executable navigation are indivisible. Repeated tool
// teaching is optional: adding guidance must not enlarge the minimum envelope
// or turn an otherwise usable source into an input-admission failure.
func packetPreparationPreview(source string, sourceBytes int64, h pcapinput.Header, limit int) (string, error) {
	required := fmt.Sprintf("# codrax-source: %s\nClassic PCAP 2.4; source_bytes=%d; link_type=%d; timestamp_resolution=%s.\nQuery material: original binary. Preparation: global header validated; packet records not queried.\nClock: native epoch seconds; no Trace-clock alignment.\nQuery (optional limit):\ntrace_query {\"source\":\"attached_trace\",\"view\":\"packet_inventory\"}\ntrace_query {\"source\":\"attached_trace\",\"view\":\"packet_flows\"}\n", source, sourceBytes, h.LinkType, h.Resolution)
	optional := []string{
		"Inventory: counts. TCP/UDP flows: directional frames/bytes, not sessions.\n",
		"view=packet_dns: UDP/53 pairs, percentiles, unanswered requests.\n",
		"packet_flows packet_target_ip: either endpoint; zero stays zero.\n",
	}
	if h.LinkType == pcapinput.LinkTypeLinuxSLL2 {
		optional = append(optional,
			"view="+tracequery.ViewPacketTCPHandshakes+": SYN/SYN-ACK/final ACK. No target.\n",
			"view="+tracequery.ViewPacketTCPOverlaps+": not proof of retransmission or loss. No target.\n",
			"view="+tracequery.ViewPacketTCPFirstByte+": first reverse data vs offset zero; not app latency. No target.\n",
		)
	}
	optional = append(optional,
		"Malformed tails: inventory/flows may be partial; DNS and TCP views require a complete scan. Preview limits do not bound the scanned population.\n",
		"No scheduler time, line or thread filters apply. Captured/original frame bytes are separate quantities, not payload or bandwidth.\n",
	)
	return preparationPreviewWithTeaching(required, optional, limit)
}

// Keep an ordered prefix of whole teaching units. Never split source labels,
// query JSON, UTF-8, or a sentence merely to fill the remaining byte budget.
func preparationPreviewWithTeaching(required string, optional []string, limit int) (string, error) {
	if len(required) > limit {
		return "", fmt.Errorf("preview budget cannot retain complete source, preparation facts and query navigation: required_bytes=%d available_bytes=%d", len(required), limit)
	}
	var preview strings.Builder
	preview.WriteString(required)
	for _, unit := range optional {
		if len(unit) > limit-preview.Len() {
			break
		}
		preview.WriteString(unit)
	}
	return preview.String(), nil
}

func previewFromHeld(ctx context.Context, path, query string, held *os.File, id filegeneration.Identity, limit int, receiptPath string) (string, bool, error) {
	if err := attachment.ValidateTextReaderAtFull(ctx, attachment.KindTrace, path, held, id.Size(), attachment.TracePhysicalLineMaxBytes); err != nil {
		return "", false, err
	}
	if err := attachment.ValidateSourceLabel(query); err != nil {
		return "", false, err
	}
	header := "# codrax-source: " + query + "\n"
	if receiptPath != "" {
		header += "# codrax-conversion-receipt: " + receiptPath + "\n"
	}
	truncated := id.Size() > int64(limit-len(header))
	if truncated {
		header += "# codrax-preview: truncated; full query material retained\n"
	}
	budget := limit - len(header)
	if budget <= 0 {
		return "", false, fmt.Errorf("trace preview limit %d cannot fit provenance headers and trace content", limit)
	}
	want := id.Size()
	if want > int64(budget) {
		want = int64(budget)
	}
	body := make([]byte, int(want))
	if _, err := io.ReadFull(io.NewSectionReader(held, 0, want), body); err != nil {
		return "", false, err
	}
	body, err := attachment.ValidatePublishableText(attachment.KindTrace, path, body, truncated)
	if err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	return header + string(body), !truncated && int64(len(body)) == id.Size(), nil
}

func validateHeld(path string, held *os.File, original filegeneration.Identity) error {
	current, err := filegeneration.FromFile(held)
	if err != nil {
		return err
	}
	bound, err := filegeneration.FromPath(path)
	if err != nil {
		return err
	}
	if !original.SameVersion(current) || !original.SameVersion(bound) {
		return fmt.Errorf("trace source generation changed during preparation: %q", path)
	}
	return nil
}
