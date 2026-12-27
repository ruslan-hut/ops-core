package tasks

import (
	"reflect"
	"testing"
)

func TestCleanTargetMetrics(t *testing.T) {
	tests := []struct {
		name string
		in   []TargetMetric
		want []TargetMetric
	}{
		{
			name: "nil -> non-nil empty",
			in:   nil,
			want: []TargetMetric{},
		},
		{
			name: "blank-name entries dropped",
			in: []TargetMetric{
				{Name: "Conversion", Value: 5.2, Unit: "%"},
				{Name: "  ", Value: 0, Unit: ""},
				{Name: "AOV", Value: 1200, Unit: "UAH"},
			},
			want: []TargetMetric{
				{Name: "Conversion", Value: 5.2, Unit: "%"},
				{Name: "AOV", Value: 1200, Unit: "UAH"},
			},
		},
		{
			name: "trims name + unit",
			in:   []TargetMetric{{Name: "  AOV  ", Value: 1200, Unit: " UAH "}},
			want: []TargetMetric{{Name: "AOV", Value: 1200, Unit: "UAH"}},
		},
		{
			name: "all-blank -> empty slice (not nil)",
			in:   []TargetMetric{{Name: ""}, {Name: " "}},
			want: []TargetMetric{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := cleanTargetMetrics(tc.in)
			if got == nil {
				t.Fatal("cleanTargetMetrics must never return nil — wire shape relies on [] vs null distinction")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("cleanTargetMetrics(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
