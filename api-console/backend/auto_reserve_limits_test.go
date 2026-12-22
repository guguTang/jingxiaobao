package main

import "testing"

func fp(v float64) *float64 { return &v }
func ip(v int) *int         { return &v }

func TestParseSuitableAge(t *testing.T) {
	cases := []struct {
		in     string
		lo, hi float64
		ok     bool
	}{
		{"1_3", 1, 3, true},
		{"0_3", 0, 3, true},
		{"2_3", 2, 3, true},
		{"0_1", 0, 1, true},
		{"1-3岁", 1, 3, true},
		{"0-3岁", 0, 3, true},
		{"", 0, 0, false},
		{"abc", 0, 0, false},
	}
	for _, c := range cases {
		lo, hi, ok := arParseSuitableAge(c.in)
		if ok != c.ok || lo != c.lo || hi != c.hi {
			t.Errorf("%q => %v %v %v", c.in, lo, hi, ok)
		}
	}
}

func TestPeopleLimitMismatch(t *testing.T) {
	child := map[string]any{"suitableAge": "1_3", "suitableAgeDesc": "1-3岁", "maxBabiesPerFamily": float64(1), "maxParentsPerFamily": float64(2), "activityType": "parent_child"}
	young := map[string]any{"suitableAge": "0_1", "maxBabiesPerFamily": float64(1), "maxParentsPerFamily": float64(1)}
	// 家长课堂：没有 maxBabiesPerFamily
	parentClass := map[string]any{"suitableAge": "0_3", "maxParentsPerFamily": float64(1), "activityType": "parent_classroom"}
	zeroBaby := map[string]any{"suitableAge": "2_3", "maxBabiesPerFamily": float64(0), "maxParentsPerFamily": float64(1)}

	check := func(name string, l arPeopleLimits, d map[string]any, wantBad bool) {
		bad, why := arPeopleLimitMismatch(l, d)
		if bad != wantBad {
			t.Errorf("%s: bad=%v want %v (%s)", name, bad, wantBad, why)
		}
	}
	check("no limits", arPeopleLimits{}, parentClass, false)
	check("age 3 in 1-3", arPeopleLimits{ChildAge: fp(3)}, child, false)
	check("age 1 in 1-3 boundary", arPeopleLimits{ChildAge: fp(1)}, child, false)
	check("age 3 not in 0-1", arPeopleLimits{ChildAge: fp(3)}, young, true)
	check("age 0.5 in 0-1", arPeopleLimits{ChildAge: fp(0.5)}, young, false)
	check("age 1.5 not in 2-3", arPeopleLimits{ChildAge: fp(1.5)}, zeroBaby, true)
	check("baby 1 ok", arPeopleLimits{BabyCount: ip(1)}, child, false)
	check("baby 2 too many", arPeopleLimits{BabyCount: ip(2)}, child, true)
	check("baby missing field", arPeopleLimits{BabyCount: ip(1)}, parentClass, true)
	check("baby 0 field", arPeopleLimits{BabyCount: ip(1)}, zeroBaby, true)
	check("parent 2 ok", arPeopleLimits{ParentCount: ip(2)}, child, false)
	check("parent 2 too many", arPeopleLimits{ParentCount: ip(2)}, young, true)
	check("combined ok", arPeopleLimits{ChildAge: fp(3), BabyCount: ip(1), ParentCount: ip(2)}, child, false)
	check("detail nil", arPeopleLimits{ParentCount: ip(1)}, nil, true)
	check("desc fallback", arPeopleLimits{ChildAge: fp(2)}, map[string]any{"suitableAgeDesc": "1-3岁"}, false)
}

func TestValidatePeopleLimits(t *testing.T) {
	if arValidatePeopleLimits(AutoReserveJobView{LimitChildAge: fp(-1)}) == nil {
		t.Error("negative age should fail")
	}
	if arValidatePeopleLimits(AutoReserveJobView{LimitBabyCount: ip(1), LimitParentCount: ip(2), LimitChildAge: fp(3)}) != nil {
		t.Error("valid limits rejected")
	}
}
