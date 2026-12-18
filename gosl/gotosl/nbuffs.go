// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gotosl

import (
	"fmt"
	"strings"
)

// A multi-buffer variable (//gosl:nbuffs n) has its values split across
// a number of buffers, of a number of values each, that are decided when
// the GPU is initialized (see gpu.Device.NBuffs): as many values per buffer
// as the device allows in one (up to Config.MaxBufferSize, if set), and as
// many buffers as it allows per shader, from the n of its //gosl:nbuffs,
// which is the minimum (for the WebGPU limits of browsers), up to
// [nbuffsReserve]. Its WGSL code is template code for each of its buffers,
// which gpu.ExpandNBuffs repeats for each, and the Go code loops over the
// <Name>NBuffs buffers of <Name>BufferSize values.

// nbuffsReserve is the number of binding numbers that are reserved for the
// buffers of a multi-buffer variable, which is the most buffers it can have,
// such that the variables after it in its group have the same binding
// numbers for any number of buffers.
const nbuffsReserve = 16

// nbuffsOthers returns the most storage buffers, other than those of the
// given multi-buffer variable, that any kernel that uses it uses, counting
// those of other multi-buffer variables at their minimum.
func (st *State) nbuffsOthers(sy *System, vr *Var) int {
	mx := 0
	for _, kn := range sy.Kernels {
		if _, ok := kn.VarsUsed[vr.Name]; !ok {
			continue
		}
		n := 0
		if sy.NTensors > 0 && len(sy.Groups) > 0 && !sy.Groups[0].Uniform {
			n++ // TensorStrides
		}
		for _, ov := range kn.VarsUsed {
			if ov == vr || sy.Groups[ov.Group].Uniform {
				continue
			}
			n += max(ov.NBuffs, 1)
		}
		mx = max(mx, n)
	}
	return mx
}

// nbuffsVars returns the multi-buffer variables of the given system.
func nbuffsVars(sy *System) []*Var {
	var vrs []*Var
	for _, gp := range sy.Groups {
		for _, vr := range gp.Vars {
			if vr.NBuffs > 1 {
				vrs = append(vrs, vr)
			}
		}
	}
	return vrs
}

// genNBuffsCheck returns the Go code that panics if the n values of the
// given multi-buffer variable need more (nb) buffers than it has.
func genNBuffsCheck(vr *Var, indent string) string {
	return fmt.Sprintf(`%[1]sif nb > %[2]sNBuffs {
%[1]s	panic(fmt.Sprintf("gosl: %[2]s needs %%d buffers for its %%d values (%%d per buffer), but this GPU device allows only %%d of them per shader (see %[2]sNBuffs, %[2]sBufferSize): use fewer values", nb, n, bsz, %[2]sNBuffs))
%[1]s}
`, indent, vr.Name)
}

// genNBuffsExpand returns the Go function that expands the template code
// of the multi-buffer variables of the given system in its shaders, and
// its name, or "" if it has none.
func (st *State) genNBuffsExpand(sy *System) (string, string) {
	vrs := nbuffsVars(sy)
	if len(vrs) == 0 {
		return "", ""
	}
	fn := "expandNBuffs" + st.genSysName(sy)
	var b strings.Builder
	fmt.Fprintf(&b, "\n// %s expands the template code of the multi-buffer variables\n// in the shaders of %s, for their numbers of buffers.\n", fn, st.genSysVar(sy))
	fmt.Fprintf(&b, "func %s(code string) string {\n\treturn gpu.ExpandNBuffs(code, map[string]gpu.NBuffs{", fn)
	for i, vr := range vrs {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%q: {N: %sNBuffs, Size: %sBufferSize}", vr.Name, vr.Name, vr.Name)
	}
	b.WriteString("})\n}\n")
	return b.String(), fn
}
