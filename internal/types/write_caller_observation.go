package types

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const WriteCallerObservationTeaching = "For an explicitly requested direct Python call and actual return (one module function, literal integer inputs), also record constraints kind=observe_call, target=src/price.py::adjust(-3), note=one unique exact request quote containing the function and inputs. Use the actual path/name/inputs. This is an observation selector, not a command or an expected value. Keep it even if predictions are planning-only; never infer an exact assertion or command invocation from it."

// CallerObservation selects an event inside an already authorized probe.
// It is not Python source and never authorizes execution.
type CallerObservation struct {
	Path      string  `json:"path"`
	Symbol    string  `json:"symbol"`
	Arguments []int64 `json:"arguments"`
	Target    string  `json:"target"`
}

var callerSignature = regexp.MustCompile("^([A-Za-z_][A-Za-z_0-9]{0,127})\\((-?[0-9]+(,-?[0-9]+){0,7})\\)$")

func RequestedCallerObservations(request WriteRequestModel) ([]CallerObservation, error) {
	var out []CallerObservation
	seen := map[string]bool{}
	for i, c := range request.Constraints {
		if c.Kind != "observe_call" {
			continue
		}
		file, signature, _ := strings.Cut(c.Target, "::")
		m := callerSignature.FindStringSubmatch(signature)
		invalid := fmt.Errorf("constraints[%d]: observe_call needs a clean repo-relative Python file::function(integer,...) and a unique verbatim request quote with that name and inputs; at most eight distinct functions, one observation each", i)
		if len(out) >= 8 || len(file) > 512 || path.Ext(file) != ".py" || !probeTargetRelativePath(file) || strings.ContainsAny(file, "\\:\x00\r\n") || m == nil || c.Note == "" || strings.Count(request.RawRequest, c.Note) != 1 {
			return nil, invalid
		}
		key := file + "::" + m[1]
		if seen[key] || !regexp.MustCompile("(^|[^a-zA-Z_0-9])"+m[1]+"([^a-zA-Z_0-9]|$)").MatchString(c.Note) {
			return nil, invalid
		}
		seen[key] = true
		obs := CallerObservation{Path: file, Symbol: m[1], Target: c.Target}
		for _, s := range strings.Split(m[2], ",") {
			v, err := strconv.ParseInt(s, 10, 64)
			if err != nil || strconv.FormatInt(v, 10) != s || !regexp.MustCompile("(^|[^a-zA-Z_0-9.+-])"+s+"([^a-zA-Z_0-9]|$)").MatchString(c.Note) {
				return nil, invalid
			}
			obs.Arguments = append(obs.Arguments, v)
		}
		out = append(out, obs)
	}
	return out, nil
}
