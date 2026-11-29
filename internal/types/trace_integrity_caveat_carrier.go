package types

// TraceIntegrityCaveatFormsPublishedBy is the carrier rule of the typed
// forms: of the forms one result declared for the caveats it published, a
// record carries exactly those whose Text equals one of the record's own
// published caveats, in that list's order, each once. The only record whose
// caveat list a request writes as notes is the event-search inventory (its
// table's notes are rebuilt from it); every other record carries none. The
// carried set is therefore a function of the record's published bytes and the
// producer's spans: equal published caveats give equal forms, whichever index
// served the query, and a record that publishes no caveat costs nothing.
func TraceIntegrityCaveatFormsPublishedBy(record ObservationRecord, forms []TraceIntegrityCaveatForm) []TraceIntegrityCaveatForm {
	if len(forms) == 0 || record.EventSearchInventory == nil || len(record.EventSearchInventory.Caveats) == 0 {
		return nil
	}
	byText := make(map[string]int, len(forms))
	for i, form := range forms {
		if _, dup := byText[form.Text]; !dup {
			byText[form.Text] = i
		}
	}
	var out []TraceIntegrityCaveatForm
	carried := map[string]bool{}
	for _, caveat := range record.EventSearchInventory.Caveats {
		i, ok := byText[caveat]
		if !ok || carried[caveat] {
			continue
		}
		carried[caveat] = true
		out = append(out, forms[i])
	}
	return out
}

func cloneTraceIntegrityCaveatForms(in []TraceIntegrityCaveatForm) []TraceIntegrityCaveatForm {
	if in == nil {
		return nil
	}
	return append([]TraceIntegrityCaveatForm(nil), in...)
}
