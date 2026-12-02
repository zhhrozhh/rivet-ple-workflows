package pleworkflows

import (
	"encoding/json"
	"math"
	"testing"
)

func TestEngineeringCaseOracles(t *testing.T) {
	var cases []struct {
		ID       string
		Inputs   map[string]json.RawMessage
		Expected map[string]float64
	}
	if err := json.Unmarshal(engineeringCases, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		num := func(key string) float64 {
			var x float64
			if err := json.Unmarshal(c.Inputs[key], &x); err != nil {
				t.Fatal(key, err)
			}
			return x
		}
		check := func(key string, x float64) {
			v, ok := c.Expected[key]
			if !ok || math.Abs(v-x) > 1e-10 {
				t.Fatalf("%s.%s got %v want %v", c.ID, key, v, x)
			}
		}
		switch c.ID {
		case "beam-eccentric-point-load":
			r := num("load_kN") * num("distance_from_left_m") / num("span_m")
			check("right_kN", r)
			check("left_kN", num("load_kN")-r)
		case "signed-spring-displacement":
			check("displacement_mm", num("force_N")/num("k_N_per_mm"))
			check("support_reaction_N", -num("force_N"))
		case "spacing-with-explicit-endpoints":
			n := math.Ceil(num("length_m") / num("max_spacing_m"))
			check("minimum_intervals", n)
			check("minimum_items", n+1)
		case "area-unit-conversion":
			a := num("width_mm") * num("height_mm") / 1e6
			check("area_m2", a)
			check("force_kN", a*num("pressure_kN_per_m2"))
		case "weighted-material-cost":
			var q, p []float64
			if json.Unmarshal(c.Inputs["quantities"], &q) != nil || json.Unmarshal(c.Inputs["unit_prices"], &p) != nil || len(q) != len(p) {
				t.Fatal(c.ID)
			}
			sum := 0.
			for i := range q {
				sum += q[i] * p[i]
			}
			check("cost", sum)
		default:
			t.Fatal("missing oracle", c.ID)
		}
	}
	found, err := findEngineeringCases(json.RawMessage(`{"query":"asymmetric support beam reaction"}`))
	var hits []struct{ ID string }
	if err != nil || json.Unmarshal(found, &hits) != nil || len(hits) == 0 || hits[0].ID != "beam-eccentric-point-load" {
		t.Fatal(string(found), err)
	}
}
