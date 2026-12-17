package service

import "testing"

func TestWeightedBinding(t *testing.T) {
	choices := []bindingChoice{{BindingID: "a", Weight: 70}, {BindingID: "b", Weight: 20}, {BindingID: "c", Weight: 10}}
	counts := map[string]int64{}
	for ticket := range int64(100) {
		b := weightedBinding(choices, func(total int64) int64 {
			if total != 100 {
				t.Fatalf("total = %d", total)
			}
			return ticket
		})
		counts[b.BindingID]++
	}
	for _, b := range choices {
		if counts[b.BindingID] != b.Weight {
			t.Fatalf("wrong split: %v", counts)
		}
	}
}
