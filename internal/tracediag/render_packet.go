package tracediag

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// Admit only reviewed public shapes through Result. The private source
// identity embedded in the query receipt is not a DTO field.
var packetDNSExactDetailTypes = packetDetails(reflect.TypeOf(tracequery.Result{}.PacketDNS).Elem(), "Members", "Percentiles")
var packetTCPExactDetailTypes = packetDetails(reflect.TypeOf(tracequery.Result{}.PacketTCPHandshakes).Elem(), "Members")
var packetOverlapsExactDetailTypes = packetDetails(reflect.TypeOf(tracequery.Result{}.PacketTCPOverlaps).Elem(), "Members")
var packetThroughputExactDetailTypes = func() map[reflect.Type]bool {
	root := reflect.TypeOf(tracequery.Result{}.PacketTCPThroughput).Elem()
	admitted := packetDetails(root, "Members")
	// All three directions share one reviewed rate shape.
	if rows, ok := root.FieldByName("Members"); ok && rows.Type.Kind() == reflect.Slice {
		if rate, ok := rows.Type.Elem().FieldByName("Initiator"); ok && rate.Type.Kind() == reflect.Struct {
			admitted[rate.Type] = true
		}
	}
	return admitted
}()

var packetFirstByteExactDetailTypes = func() map[reflect.Type]bool {
	root := reflect.TypeOf(tracequery.Result{}.PacketTCPFirstByte).Elem()
	admitted := packetDetails(root, "Members")
	// All four optional points share the same reviewed DTO. Preserve a
	// present zero interval without admitting arbitrary nested structs.
	if rows, ok := root.FieldByName("Members"); ok && rows.Type.Kind() == reflect.Slice {
		if point, ok := rows.Type.Elem().FieldByName("FirstReverse"); ok && point.Type.Kind() == reflect.Pointer {
			admitted[point.Type.Elem()] = true
		}
	}
	return admitted
}()

func packetDetails(root reflect.Type, collections ...string) map[reflect.Type]bool {
	admitted := map[reflect.Type]bool{root: true}
	for _, name := range collections {
		if f, ok := root.FieldByName(name); ok && f.Type.Kind() == reflect.Slice {
			admitted[f.Type.Elem()] = true
		}
	}
	return admitted
}

func isEmbeddedDNSPair(owner reflect.Type, field reflect.StructField) bool {
	return field.Anonymous && field.Tag.Get("json") == "" && field.Name == "DNSPair" &&
		packetDNSExactDetailTypes[owner] && packetDNSExactDetailTypes[field.Type]
}

// Row positions come from the typed renderer, never from matching report text.
// The native preview census and the report's actually written complete rows
// have separate authorities, including when the outer report cap is reached.
type packetReportAccounting struct {
	memberRows   []int
	categoryRows []int
	dns          bool
	unanswered   []int
	nativeStatus string
	failure      string
}

func (a *packetReportAccounting) summary(shownLines int) string {
	visible := func(rows []int) int {
		count := 0
		for _, row := range rows {
			if row < shownLines {
				count++
			}
		}
		return count
	}
	members, categories := visible(a.memberRows), visible(a.categoryRows)
	if a.dns {
		unanswered := visible(a.unanswered)
		return fmt.Sprintf("native_status=%s native_preview_members=%d displayed_members=%d undisplayed_preview_members=%d native_percentiles=%d displayed_percentiles=%d native_preview_unanswered=%d displayed_unanswered=%d; 分位见证不另计配对，展示省略不改变原生聚合或查询完成状态", a.nativeStatus, len(a.memberRows), members, len(a.memberRows)-members, len(a.categoryRows), categories, len(a.unanswered), unanswered)
	}
	return fmt.Sprintf("native_status=%s native_preview_members=%d displayed_members=%d undisplayed_preview_members=%d native_classification_entries=%d displayed_classification_entries=%d undisplayed_classification_entries=%d%s; 展示省略不改变原生聚合或查询完成状态", a.nativeStatus, len(a.memberRows), members, len(a.memberRows)-members, len(a.categoryRows), categories, len(a.categoryRows)-categories, a.failure)
}

// Packet records and endpoint groups are bounded native preview members. Each
// member is one physical report line, retaining every existing exact DTO path
// and value. This keeps both line caps and their prefix contract while making
// a member indivisible at either cap. Compact classification/exclusion rows
// precede members; required scalars, header, clocks and failure stay first.
// Nothing here changes the native result, its preview size or its completion.
func renderPacketStepBody(step *Step, res *tracequery.Result) stepBody {
	sink := &bodySink{cap: step.EffectiveMaxLines()}
	a := &packetReportAccounting{}
	emit := func(line string) {
		// Native tokens may contain quoted text. No embedded newline can create
		// uncounted physical lines or split one admitted semantic member.
		sink.emit(strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(line))
	}
	renderResultMeta(res, emit)
	var root reflect.Value
	var categories []string
	switch res.View {
	case tracequery.ViewPacketInventory:
		root = reflect.ValueOf(res.PacketInventory).Elem()
		categories = []string{"Protocols", "DecodeStatuses", "Directions"}
	case tracequery.ViewPacketFlows:
		root = reflect.ValueOf(res.PacketFlows).Elem()
		categories = []string{"Ungrouped"}
	case tracequery.ViewPacketDNS:
		root = reflect.ValueOf(res.PacketDNS).Elem()
		categories = []string{"Percentiles"}
		a.dns = true
	case tracequery.ViewPacketTCPHandshakes:
		root = reflect.ValueOf(res.PacketTCPHandshakes).Elem()
	case tracequery.ViewPacketTCPOverlaps:
		root = reflect.ValueOf(res.PacketTCPOverlaps).Elem()
	case tracequery.ViewPacketTCPFirstByte:
		root = reflect.ValueOf(res.PacketTCPFirstByte).Elem()
	case tracequery.ViewPacketTCPThroughput:
		root = reflect.ValueOf(res.PacketTCPThroughput).Elem()
	}
	a.nativeStatus = formatScalar(root.FieldByName("Status"))
	if failure := root.FieldByName("Failure"); failure.IsValid() && !failure.IsNil() {
		var lines []string
		renderExactNativeDTO(failure.Elem(), "failure", func(line string) { lines = append(lines, line) }, 0, nil)
		a.failure = " native_failure={" + strings.Join(lines, " | ") + "}"
	}
	path := res.View
	emit("明细 " + path + ":")
	// A shallow display copy keeps all scalar/optional fields and any future
	// additions visible through the reviewed exact DTO walker. Only these
	// existing collections receive a separate atomic display schedule.
	head := reflect.New(root.Type()).Elem()
	head.Set(root)
	for _, field := range append([]string{"Members"}, categories...) {
		value := head.FieldByName(field)
		value.Set(reflect.Zero(value.Type()))
	}
	if a.dns {
		head.FieldByName("UnansweredRequestRecords").SetZero()
	}
	renderExactNativeDTO(head, path, emit, 0, &nonEventDetailPolicy)
	emitCollection := func(name string, positions *[]int) {
		field, _ := root.Type().FieldByName(name)
		members := root.FieldByIndex(field.Index)
		for i := 0; i < members.Len(); i++ {
			var lines []string
			walkDetailWithPolicy(members.Index(i), fmt.Sprintf("%s.%s[%d]", path, jsonTagName(field), i), func(line string) { lines = append(lines, line) }, 1, &nonEventDetailPolicy)
			if len(lines) != 0 {
				*positions = append(*positions, sink.total)
				emit(strings.Join(lines, " | "))
			}
		}
	}
	for _, name := range categories {
		emitCollection(name, &a.categoryRows)
	}
	if a.dns {
		// Keep the unmatched preview ahead of ordinary pairs, like the
		// native members table. Percentiles already show paired witnesses.
		emitCollection("UnansweredRequestRecords", &a.unanswered)
	}
	emitCollection("Members", &a.memberRows)
	return stepBody{lines: sink.lines, total: sink.total, packet: a}
}
