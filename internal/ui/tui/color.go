/**
 * Oklab and OKHSL to sRGB conversion, adapted from the Pi terminal package.
 *
 * Oklab and OKHSL are Björn Ottosson's color spaces; OKHSL's saturation is relative to the sRGB gamut at
 * each hue and lightness. This is a port of his reference implementation (https://bottosson.github.io/posts/colorpicker/),
 * Copyright (c) 2021 Björn Ottosson, used under the MIT license:
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy of this software and
 * associated documentation files (the "Software"), to deal in the Software without restriction, including
 * without limitation the rights to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 * copies of the Software, and to permit persons to whom the Software is furnished to do so, subject to the
 * following conditions: The above copyright notice and this permission notice shall be included in all
 * copies or substantial portions of the Software. THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY
 * KIND, EXPRESS OR IMPLIED.
 */

package tui

import (
	"fmt"
	"math"
)

func linearRGB(l, a, b float64) (float64, float64, float64) {
	cube := func(x float64) float64 { return x * x * x }
	x := cube(l + .3963377774*a + .2158037573*b)
	y := cube(l - .1055613458*a - .0638541728*b)
	z := cube(l - .0894841775*a - 1.291485548*b)
	return 4.0767416621*x - 3.3077115913*y + .2309699292*z, -1.2684380046*x + 2.6097574011*y - .3413193965*z, -.0041960863*x - .7034186147*y + 1.707614701*z
}

// Find the in-gamut boundary by bisecting the constant-lightness ray.
func boundary(l, a, b float64) float64 {
	lo, hi := 0.0, 0.6
	for range 24 {
		c := (lo + hi) / 2
		r, g, blue := linearRGB(l, c*a, c*b)
		if min(r, g, blue) < 0 || max(r, g, blue) > 1 {
			hi = c
		} else {
			lo = c
		}
	}
	return lo
}

func chroma(l, a, b, s float64) float64 {
	lo, hi := 0.0, 1.0
	for range 24 {
		left, right := (2*lo+hi)/3, (lo+2*hi)/3
		if boundary(left, a, b) < boundary(right, a, b) {
			lo = left
		} else {
			hi = right
		}
	}
	peak := (lo + hi) / 2
	top := boundary(l, a, b)
	k := top / (boundary(peak, a, b) * min(l/peak, (1-l)/(1-peak)))
	midS := .11516993 + 1/(7.4477897+4.1590124*b+a*(-2.19557347+1.75198401*b+a*(-2.13704948-10.02301043*b+a*(-4.24894561+5.38770819*b+4.69891013*a))))
	midT := .11239642 + 1/(1.6132032-.68124379*b+a*(.40370612+.90148123*b+a*(-.27087943+.6122399*b+a*(.00299215-.45399568*b-.14661872*a))))
	mid := .9 * k * math.Pow(math.Pow(l*midS, -4)+math.Pow((1-l)*midT, -4), -.25)
	base := 1 / math.Hypot(1/(l*.4), 1/((1-l)*.8))
	if s < .8 {
		t := 1.25 * s
		return t * .8 * base / (1 - (1-.8*base/mid)*t)
	}
	t := 5 * (s - .8)
	gain := .3125 * mid * mid / base
	return mid + t*gain/(1-(1-gain/(top-mid))*t)
}

func perceptual(h, s, l float64, hsl bool) string {
	b, a := math.Sincos(h * math.Pi / 180)
	if hsl {
		l = (l*l + .206*l) / ((1.206 / 1.03) * (l + .03))
		if l > 0 && l < 1 && s > 0 {
			s = chroma(l, a, b, s)
		} else {
			s = 0
		}
	} else {
		s = min(s, boundary(l, a, b))
	}
	r, g, blue := linearRGB(l, a*s, b*s)
	encode := func(v float64) int {
		if v > .0031308 {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		} else {
			v *= 12.92
		}
		return int(math.Round(255 * min(1.0, max(0.0, v))))
	}
	return fmt.Sprintf("#%02x%02x%02x", encode(r), encode(g), encode(blue))
}
