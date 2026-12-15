// Package qrcode implements a zero-dependency ISO/IEC 18004 Byte-mode QR code
// encoder (ECC Level L, Versions 1..20, up to 858 bytes) plus compact terminal
// Unicode half-block rendering so both desktop native UI and headless skeind
// CLI can generate scannable pairing QR codes without external dependencies.
package qrcode

import (
	"fmt"
	"strings"
)

// QuietZone is the ISO/IEC 18004 quiet zone width in modules (4).
const QuietZone = 4

// Matrix represents a square ISO/IEC 18004 QR code bitmap (true = dark module).
type Matrix struct {
	Version int
	Size    int
	Modules []bool
	fnMask  []bool
}

// At reports whether module (x, y) is dark. Out-of-bounds coordinates return false.
func (m *Matrix) At(x, y int) bool {
	if m == nil || x < 0 || y < 0 || x >= m.Size || y >= m.Size {
		return false
	}
	return m.Modules[y*m.Size+x]
}

type versionSpec struct {
	alignCenters []int
	eccPerBlock  int
	g1Blocks     int
	g1DataCW     int
	g2Blocks     int
	g2DataCW     int
}

// ISO/IEC 18004 Error Correction Level L table for Versions 1..20 (supports up to 858 bytes).
var specsL = [21]versionSpec{
	{}, // 0 unused
	{alignCenters: nil, eccPerBlock: 7, g1Blocks: 1, g1DataCW: 19},                                                // V1 (21x21)
	{alignCenters: []int{6, 18}, eccPerBlock: 10, g1Blocks: 1, g1DataCW: 34},                                      // V2 (25x25)
	{alignCenters: []int{6, 22}, eccPerBlock: 15, g1Blocks: 1, g1DataCW: 55},                                      // V3 (29x29)
	{alignCenters: []int{6, 26}, eccPerBlock: 20, g1Blocks: 1, g1DataCW: 80},                                      // V4 (33x33)
	{alignCenters: []int{6, 30}, eccPerBlock: 26, g1Blocks: 1, g1DataCW: 108},                                     // V5 (37x37)
	{alignCenters: []int{6, 34}, eccPerBlock: 18, g1Blocks: 2, g1DataCW: 68},                                      // V6 (41x41)
	{alignCenters: []int{6, 22, 38}, eccPerBlock: 20, g1Blocks: 2, g1DataCW: 78},                                  // V7 (45x45)
	{alignCenters: []int{6, 24, 42}, eccPerBlock: 24, g1Blocks: 2, g1DataCW: 97},                                  // V8 (49x49)
	{alignCenters: []int{6, 26, 46}, eccPerBlock: 30, g1Blocks: 2, g1DataCW: 116},                                 // V9 (53x53)
	{alignCenters: []int{6, 28, 50}, eccPerBlock: 18, g1Blocks: 2, g1DataCW: 68, g2Blocks: 2, g2DataCW: 69},       // V10
	{alignCenters: []int{6, 30, 54}, eccPerBlock: 20, g1Blocks: 4, g1DataCW: 81},                                  // V11
	{alignCenters: []int{6, 32, 58}, eccPerBlock: 24, g1Blocks: 2, g1DataCW: 92, g2Blocks: 2, g2DataCW: 93},       // V12
	{alignCenters: []int{6, 34, 62}, eccPerBlock: 26, g1Blocks: 4, g1DataCW: 107},                                 // V13
	{alignCenters: []int{6, 26, 46, 66}, eccPerBlock: 30, g1Blocks: 3, g1DataCW: 115, g2Blocks: 1, g2DataCW: 116}, // V14
	{alignCenters: []int{6, 26, 48, 70}, eccPerBlock: 22, g1Blocks: 5, g1DataCW: 87, g2Blocks: 1, g2DataCW: 88},   // V15
	{alignCenters: []int{6, 26, 50, 74}, eccPerBlock: 24, g1Blocks: 5, g1DataCW: 98, g2Blocks: 1, g2DataCW: 99},   // V16
	{alignCenters: []int{6, 30, 54, 78}, eccPerBlock: 28, g1Blocks: 1, g1DataCW: 107, g2Blocks: 5, g2DataCW: 108}, // V17
	{alignCenters: []int{6, 30, 56, 82}, eccPerBlock: 30, g1Blocks: 5, g1DataCW: 120, g2Blocks: 1, g2DataCW: 121}, // V18
	{alignCenters: []int{6, 30, 58, 86}, eccPerBlock: 28, g1Blocks: 3, g1DataCW: 113, g2Blocks: 4, g2DataCW: 114}, // V19
	{alignCenters: []int{6, 34, 62, 90}, eccPerBlock: 28, g1Blocks: 3, g1DataCW: 107, g2Blocks: 5, g2DataCW: 108}, // V20
}

func (s versionSpec) totalDataCW() int {
	return s.g1Blocks*s.g1DataCW + s.g2Blocks*s.g2DataCW
}

// Encode encodes payload as an ISO/IEC 18004 Byte-mode QR code (ECC Level L).
func Encode(payload []byte) (*Matrix, error) {
	version := 0
	for v := 1; v < len(specsL); v++ {
		spec := specsL[v]
		charCountBits := 8
		if v >= 10 {
			charCountBits = 16
		}
		neededBits := 4 + charCountBits + len(payload)*8
		if neededBits <= spec.totalDataCW()*8 {
			version = v
			break
		}
	}
	if version == 0 {
		return nil, fmt.Errorf("qrcode: payload too large (%d bytes)", len(payload))
	}

	spec := specsL[version]
	totalDataCW := spec.totalDataCW()

	// Encode Byte-mode bitstream: mode 0100 + count + bytes + terminator + pad bytes.
	bits := make([]bool, 0, totalDataCW*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, ((val>>i)&1) != 0)
		}
	}
	appendBits(0b0100, 4)
	if version >= 10 {
		appendBits(len(payload), 16)
	} else {
		appendBits(len(payload), 8)
	}
	for _, b := range payload {
		appendBits(int(b), 8)
	}
	for len(bits) < totalDataCW*8 && len(bits) < cap(bits) {
		// Up to 4 terminator zero bits.
		if rem := totalDataCW*8 - len(bits); rem > 0 {
			term := min(4, rem)
			appendBits(0, term)
		}
		break
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	dataCW := make([]byte, totalDataCW)
	for i := 0; i < len(bits)/8 && i < totalDataCW; i++ {
		var b byte
		for k := 0; k < 8; k++ {
			if bits[i*8+k] {
				b |= 1 << (7 - k)
			}
		}
		dataCW[i] = b
	}
	padIdx := 0
	for i := len(bits) / 8; i < totalDataCW; i++ {
		if padIdx%2 == 0 {
			dataCW[i] = 0xEC
		} else {
			dataCW[i] = 0x11
		}
		padIdx++
	}

	// Split data into blocks and compute Reed-Solomon ECC codewords.
	gen := rsGeneratorPoly(spec.eccPerBlock)
	numBlocks := spec.g1Blocks + spec.g2Blocks
	blocks := make([][]byte, numBlocks)
	eccBlocks := make([][]byte, numBlocks)
	offset := 0
	for b := 0; b < numBlocks; b++ {
		cwLen := spec.g1DataCW
		if b >= spec.g1Blocks {
			cwLen = spec.g2DataCW
		}
		blk := dataCW[offset : offset+cwLen]
		offset += cwLen
		blocks[b] = blk
		eccBlocks[b] = rsRemainder(blk, gen)
	}

	// Interleave data codewords, then ECC codewords.
	maxDataLen := max(spec.g1DataCW, spec.g2DataCW)
	stream := make([]byte, 0, totalDataCW+numBlocks*spec.eccPerBlock)
	for i := 0; i < maxDataLen; i++ {
		for b := 0; b < numBlocks; b++ {
			if i < len(blocks[b]) {
				stream = append(stream, blocks[b][i])
			}
		}
	}
	for i := 0; i < spec.eccPerBlock; i++ {
		for b := 0; b < numBlocks; b++ {
			stream = append(stream, eccBlocks[b][i])
		}
	}

	size := version*4 + 17
	base := &Matrix{
		Version: version,
		Size:    size,
		Modules: make([]bool, size*size),
		fnMask:  make([]bool, size*size),
	}
	base.drawFunctionPatterns(spec.alignCenters)
	base.placeDataBits(stream)

	bestMask := 0
	bestPenalty := int(^uint(0) >> 1)
	var bestModules []bool
	for mask := 0; mask < 8; mask++ {
		cand := base.clone()
		cand.applyMask(mask)
		cand.drawFormatBits(mask)
		if p := cand.penalty(); p < bestPenalty {
			bestPenalty = p
			bestMask = mask
			bestModules = cand.Modules
		}
	}
	base.Modules = bestModules
	base.drawFormatBits(bestMask)
	return base, nil
}

// RenderTerminal renders the QR matrix using Unicode half-block characters
// (packing 2 module rows per terminal line) with an explicit quiet zone.
// Because most SSH terminals have dark backgrounds, inverted=true renders
// light modules as solid foreground blocks (creating a bright white background
// with dark QR dots that mobile cameras scan reliably on dark terminals).
func (m *Matrix) RenderTerminal(quiet int, inverted bool) string {
	if m == nil || m.Size <= 0 {
		return ""
	}
	if quiet < 0 {
		quiet = 0
	}
	total := m.Size + quiet*2
	isPainted := func(mx, my int) bool {
		dark := m.At(mx-quiet, my-quiet)
		if inverted {
			return !dark
		}
		return dark
	}

	var sb strings.Builder
	for y := 0; y < total; y += 2 {
		for x := 0; x < total; x++ {
			top := isPainted(x, y)
			bottom := false
			if y+1 < total {
				bottom = isPainted(x, y+1)
			} else if inverted {
				// Bottom padding row outside odd total height stays light in inverted mode.
				bottom = true
			}
			switch {
			case top && bottom:
				sb.WriteRune('█')
			case top && !bottom:
				sb.WriteRune('▀')
			case !top && bottom:
				sb.WriteRune('▄')
			default:
				sb.WriteRune(' ')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (m *Matrix) clone() *Matrix {
	return &Matrix{
		Version: m.Version,
		Size:    m.Size,
		Modules: append([]bool(nil), m.Modules...),
		fnMask:  m.fnMask,
	}
}

func (m *Matrix) setFn(x, y int, dark bool) {
	if x < 0 || y < 0 || x >= m.Size || y >= m.Size {
		return
	}
	idx := y*m.Size + x
	m.Modules[idx] = dark
	m.fnMask[idx] = true
}

func (m *Matrix) drawFunctionPatterns(align []int) {
	// Timing patterns
	for i := 0; i < m.Size; i++ {
		dark := i%2 == 0
		m.setFn(6, i, dark)
		m.setFn(i, 6, dark)
	}

	// Three 7x7 finder patterns + 1-module white separators
	drawFinder := func(ox, oy int) {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				x, y := ox+dx, oy+dy
				if x < 0 || y < 0 || x >= m.Size || y >= m.Size {
					continue
				}
				dist := max(absInt(dx-3), absInt(dy-3))
				dark := dist != 2 && dist != 4
				m.setFn(x, y, dark)
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(m.Size-7, 0)
	drawFinder(0, m.Size-7)

	// Alignment patterns
	for i, cy := range align {
		for j, cx := range align {
			if (i == 0 && j == 0) || (i == 0 && j == len(align)-1) || (i == len(align)-1 && j == 0) {
				continue
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					dist := max(absInt(dx), absInt(dy))
					m.setFn(cx+dx, cy+dy, dist != 1)
				}
			}
		}
	}

	// Reserve format info strips + dark module
	for i := 0; i <= 8; i++ {
		if i != 6 {
			m.setFn(8, i, false)
			m.setFn(i, 8, false)
		}
	}
	for i := m.Size - 8; i < m.Size; i++ {
		m.setFn(8, i, false)
		m.setFn(i, 8, false)
	}
	m.setFn(8, m.Size-8, true)

	// Version info for Version >= 7
	if m.Version >= 7 {
		rem := m.Version
		for i := 0; i < 12; i++ {
			rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
		}
		bits := (m.Version << 12) | rem
		for i := 0; i < 18; i++ {
			bit := ((bits >> i) & 1) != 0
			a := m.Size - 11 + i%3
			b := i / 3
			m.setFn(a, b, bit)
			m.setFn(b, a, bit)
		}
	}
}

func (m *Matrix) drawFormatBits(mask int) {
	// ECC Level L indicator = 01
	data := (0b01 << 3) | mask
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := ((data << 10) | rem) ^ 0x5412

	for i := 0; i <= 5; i++ {
		m.setFn(8, i, ((bits>>i)&1) != 0)
	}
	m.setFn(8, 7, ((bits>>6)&1) != 0)
	m.setFn(8, 8, ((bits>>7)&1) != 0)
	m.setFn(7, 8, ((bits>>8)&1) != 0)
	for i := 9; i < 15; i++ {
		m.setFn(14-i, 8, ((bits>>i)&1) != 0)
	}
	for i := 0; i < 8; i++ {
		m.setFn(m.Size-1-i, 8, ((bits>>i)&1) != 0)
	}
	for i := 8; i < 15; i++ {
		m.setFn(8, m.Size-15+i, ((bits>>i)&1) != 0)
	}
	m.setFn(8, m.Size-8, true)
}

func (m *Matrix) placeDataBits(stream []byte) {
	bitIdx := 0
	totalBits := len(stream) * 8
	up := true
	for right := m.Size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := 0; step < m.Size; step++ {
			y := step
			if up {
				y = m.Size - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				x := right - dx
				idx := y*m.Size + x
				if m.fnMask[idx] {
					continue
				}
				if bitIdx < totalBits {
					m.Modules[idx] = ((stream[bitIdx>>3] >> (7 - (bitIdx & 7))) & 1) != 0
					bitIdx++
				}
			}
		}
		up = !up
	}
}

func (m *Matrix) applyMask(mask int) {
	for y := 0; y < m.Size; y++ {
		for x := 0; x < m.Size; x++ {
			idx := y*m.Size + x
			if m.fnMask[idx] {
				continue
			}
			var invert bool
			switch mask {
			case 0:
				invert = (x+y)%2 == 0
			case 1:
				invert = y%2 == 0
			case 2:
				invert = x%3 == 0
			case 3:
				invert = (x+y)%3 == 0
			case 4:
				invert = (y/2+x/3)%2 == 0
			case 5:
				invert = (x*y)%2+(x*y)%3 == 0
			case 6:
				invert = ((x*y)%2+(x*y)%3)%2 == 0
			case 7:
				invert = ((x+y)%2+(x*y)%3)%2 == 0
			}
			if invert {
				m.Modules[idx] = !m.Modules[idx]
			}
		}
	}
}

func (m *Matrix) penalty() int {
	pen := 0
	// Rule 1: 5+ consecutive same-color modules in rows/cols
	for y := 0; y < m.Size; y++ {
		run := 1
		prev := m.At(0, y)
		for x := 1; x < m.Size; x++ {
			cur := m.At(x, y)
			if cur == prev {
				run++
				if run == 5 {
					pen += 3
				} else if run > 5 {
					pen++
				}
			} else {
				prev = cur
				run = 1
			}
		}
	}
	for x := 0; x < m.Size; x++ {
		run := 1
		prev := m.At(x, 0)
		for y := 1; y < m.Size; y++ {
			cur := m.At(x, y)
			if cur == prev {
				run++
				if run == 5 {
					pen += 3
				} else if run > 5 {
					pen++
				}
			} else {
				prev = cur
				run = 1
			}
		}
	}
	// Rule 2: 2x2 blocks
	for y := 0; y < m.Size-1; y++ {
		for x := 0; x < m.Size-1; x++ {
			c := m.At(x, y)
			if c == m.At(x+1, y) && c == m.At(x, y+1) && c == m.At(x+1, y+1) {
				pen += 3
			}
		}
	}
	return pen
}

func rsGeneratorPoly(degree int) []byte {
	res := make([]byte, degree)
	res[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := 0; j < degree; j++ {
			res[j] = gfMul(res[j], root)
			if j+1 < degree {
				res[j] ^= res[j+1]
			}
		}
		root = gfMul(root, 0x02)
	}
	return res
}

func rsRemainder(data, gen []byte) []byte {
	res := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ res[0]
		copy(res, res[1:])
		res[len(res)-1] = 0
		for i, g := range gen {
			res[i] ^= gfMul(g, factor)
		}
	}
	return res
}

func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x1D)
		if ((y >> i) & 1) != 0 {
			z ^= x
		}
	}
	return z
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
