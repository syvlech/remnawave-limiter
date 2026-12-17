package ipaddr

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"v4", "198.51.100.80", "198.51.100.80"},
		{"v4_port", "198.51.100.80:51234", "198.51.100.80"},
		{"v6_plain", "2001:db8:a:b::1", "2001:db8:a:b::1"},
		{"v6_bracketed", "[2001:db8:a:b::1]", "2001:db8:a:b::1"},
		{"v6_bracketed_port", "[2001:db8:a:b::1]:443", "2001:db8:a:b::1"},
		{"v6_uppercase_long", "[2001:DB8:A:B:0:0:0:1]", "2001:db8:a:b::1"},
		{"v4_mapped", "::ffff:198.51.100.80", "198.51.100.80"},
		{"spaces", " [2001:db8::1] ", "2001:db8::1"},
		{"invalid", "not-an-ip", "not-an-ip"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Normalize(tc.in); got != tc.want {
				t.Errorf("Normalize(%q) = %q, ожидалось %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParse(t *testing.T) {
	for _, in := range []string{"[2001:db8::1]", "[2001:db8::1]:80", "2001:db8::1", "192.0.2.4", "192.0.2.4:80"} {
		if Parse(in) == nil {
			t.Errorf("Parse(%q) = nil, адрес должен разбираться", in)
		}
	}
	for _, in := range []string{"", "x", "[x]", "192.0.2"} {
		if Parse(in) != nil {
			t.Errorf("Parse(%q) != nil, строка не должна разбираться", in)
		}
	}
}

func TestV6Prefix64(t *testing.T) {
	a := Parse("[2001:db8:a:b:aaaa:1:2:3]")
	b := Parse("2001:db8:a:b:bbbb::9")
	c := Parse("2001:db8:a:c::1")
	if Prefix64(a) != Prefix64(b) || Prefix64(a) == Prefix64(c) {
		t.Errorf("Prefix64: %q %q %q", Prefix64(a), Prefix64(b), Prefix64(c))
	}
	if Prefix64(Parse("192.0.2.4")) != "" {
		t.Error("Prefix64 для IPv4 должен быть пустым")
	}
}
