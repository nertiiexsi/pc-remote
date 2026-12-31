package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
)

type qrVersionSpec struct {
	version int
	dataCW  int
	ecPerB  int
	g1Count int
	g1Data  int
	g2Count int
	g2Data  int
	align   []int
}

var qrSpecsM = []qrVersionSpec{
	{1, 16, 10, 1, 16, 0, 0, nil},
	{2, 28, 16, 1, 28, 0, 0, []int{6, 18}},
	{3, 44, 26, 1, 44, 0, 0, []int{6, 22}},
	{4, 64, 18, 2, 32, 0, 0, []int{6, 26}},
	{5, 86, 24, 2, 43, 0, 0, []int{6, 30}},
	{6, 108, 16, 4, 27, 0, 0, []int{6, 34}},
	{7, 124, 18, 4, 31, 0, 0, []int{6, 22, 38}},
	{8, 154, 22, 2, 38, 2, 39, []int{6, 24, 42}},
	{9, 182, 22, 3, 36, 2, 37, []int{6, 26, 46}},
	{10, 216, 26, 4, 43, 1, 44, []int{6, 28, 50}},
	{11, 254, 30, 1, 50, 4, 51, []int{6, 30, 54}},
	{12, 290, 22, 6, 36, 2, 37, []int{6, 32, 58}},
}

func gfMul(a, b byte) byte {
	var res byte
	for b != 0 {
		if (b & 1) != 0 {
			res ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1D
		}
		b >>= 1
	}
	return res
}

func rsGenerator(deg int) []byte {
	poly := []byte{1}
	root := byte(1)
	for i := 0; i < deg; i++ {
		next := make([]byte, len(poly)+1)
		for j, c := range poly {
			next[j] ^= c
			next[j+1] ^= gfMul(c, root)
		}
		poly = next
		root = gfMul(root, 2)
	}
	return poly
}

func rsRemainder(data []byte, ecLen int) []byte {
	gen := rsGenerator(ecLen)
	rem := make([]byte, ecLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		for j := 0; j < ecLen; j++ {
			rem[j] ^= gfMul(gen[j+1], factor)
		}
	}
	return rem
}

type bitBuf struct {
	bits []bool
}

func (b *bitBuf) write(val uint32, count int) {
	for i := count - 1; i >= 0; i-- {
		b.bits = append(b.bits, ((val>>uint(i))&1) != 0)
	}
}

func encodeQRBytes(data []byte) ([][]bool, error) {
	var spec *qrVersionSpec
	for i := range qrSpecsM {
		s := &qrSpecsM[i]
		ccBits := 8
		if s.version >= 10 {
			ccBits = 16
		}
		totalBits := 4 + ccBits + len(data)*8
		if totalBits <= s.dataCW*8 {
			spec = s
			break
		}
	}
	if spec == nil {
		return nil, errors.New("qr payload too large")
	}

	var bb bitBuf
	bb.write(0b0100, 4)
	ccBits := 8
	if spec.version >= 10 {
		ccBits = 16
	}
	bb.write(uint32(len(data)), ccBits)
	for _, by := range data {
		bb.write(uint32(by), 8)
	}
	maxBits := spec.dataCW * 8
	term := maxBits - len(bb.bits)
	if term > 4 {
		term = 4
	}
	if term > 0 {
		bb.write(0, term)
	}
	for len(bb.bits)%8 != 0 {
		bb.bits = append(bb.bits, false)
	}
	cw := make([]byte, 0, spec.dataCW)
	for i := 0; i < len(bb.bits); i += 8 {
		var v byte
		for j := 0; j < 8; j++ {
			v <<= 1
			if bb.bits[i+j] {
				v |= 1
			}
		}
		cw = append(cw, v)
	}
	pad := []byte{0xEC, 0x11}
	for pi := 0; len(cw) < spec.dataCW; pi++ {
		cw = append(cw, pad[pi&1])
	}

	var dataBlocks [][]byte
	var ecBlocks [][]byte
	offset := 0
	for i := 0; i < spec.g1Count; i++ {
		blk := make([]byte, spec.g1Data)
		copy(blk, cw[offset:offset+spec.g1Data])
		offset += spec.g1Data
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, spec.ecPerB))
	}
	for i := 0; i < spec.g2Count; i++ {
		blk := make([]byte, spec.g2Data)
		copy(blk, cw[offset:offset+spec.g2Data])
		offset += spec.g2Data
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, spec.ecPerB))
	}

	var final []byte
	maxDataLen := spec.g1Data
	if spec.g2Data > maxDataLen {
		maxDataLen = spec.g2Data
	}
	for i := 0; i < maxDataLen; i++ {
		for _, blk := range dataBlocks {
			if i < len(blk) {
				final = append(final, blk[i])
			}
		}
	}
	for i := 0; i < spec.ecPerB; i++ {
		for _, blk := range ecBlocks {
			final = append(final, blk[i])
		}
	}

	size := spec.version*4 + 17
	base := make([][]bool, size)
	fixed := make([][]bool, size)
	for y := 0; y < size; y++ {
		base[y] = make([]bool, size)
		fixed[y] = make([]bool, size)
	}

	setFixed := func(x, y int, dark bool) {
		if x >= 0 && x < size && y >= 0 && y < size {
			base[y][x] = dark
			fixed[y][x] = true
		}
	}

	drawFinder := func(ox, oy int) {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				x := ox + dx
				y := oy + dy
				if x < 0 || x >= size || y < 0 || y >= size {
					continue
				}
				dark := false
				if dx >= 0 && dx <= 6 && dy >= 0 && dy <= 6 {
					if dx == 0 || dx == 6 || dy == 0 || dy == 6 {
						dark = true
					} else if dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4 {
						dark = true
					}
				}
				setFixed(x, y, dark)
			}
		}
	}

	drawFinder(0, 0)
	drawFinder(size-7, 0)
	drawFinder(0, size-7)

	for i := 8; i < size-8; i++ {
		dark := (i % 2) == 0
		setFixed(i, 6, dark)
		setFixed(6, i, dark)
	}

	if len(spec.align) > 0 {
		lastIdx := len(spec.align) - 1
		for yi, cy := range spec.align {
			for xi, cx := range spec.align {
				if (xi == 0 && yi == 0) || (xi == lastIdx && yi == 0) || (xi == 0 && yi == lastIdx) {
					continue
				}
				for dy := -2; dy <= 2; dy++ {
					for dx := -2; dx <= 2; dx++ {
						dark := dx == -2 || dx == 2 || dy == -2 || dy == 2 || (dx == 0 && dy == 0)
						setFixed(cx+dx, cy+dy, dark)
					}
				}
			}
		}
	}

	for i := 0; i <= 8; i++ {
		if !fixed[8][i] {
			setFixed(i, 8, false)
		}
		if !fixed[i][8] {
			setFixed(8, i, false)
		}
	}
	for i := size - 8; i < size; i++ {
		setFixed(i, 8, false)
	}
	for i := size - 7; i < size; i++ {
		setFixed(8, i, false)
	}
	setFixed(8, size-8, true)

	if spec.version >= 7 {
		vBits := versionInfoBits(spec.version)
		for i := 0; i < 18; i++ {
			dark := ((vBits >> uint(i)) & 1) != 0
			a := size - 11 + (i % 3)
			b := i / 3
			setFixed(a, b, dark)
			setFixed(b, a, dark)
		}
	}

	var dataBits []bool
	for _, by := range final {
		for i := 7; i >= 0; i-- {
			dataBits = append(dataBits, ((by>>uint(i))&1) != 0)
		}
	}

	bitIdx := 0
	up := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := 0; step < size; step++ {
			y := step
			if up {
				y = size - 1 - step
			}
			for col := 0; col < 2; col++ {
				x := right - col
				if fixed[y][x] {
					continue
				}
				if bitIdx < len(dataBits) {
					base[y][x] = dataBits[bitIdx]
					bitIdx++
				}
			}
		}
		up = !up
	}

	bestMask := 0
	bestScore := 1 << 30
	var bestGrid [][]bool
	for mask := 0; mask < 8; mask++ {
		grid := cloneGrid(base)
		applyMask(grid, fixed, mask)
		writeFormatBits(grid, mask)
		score := penaltyScore(grid)
		if score < bestScore {
			bestScore = score
			bestMask = mask
			bestGrid = grid
		}
	}
	_ = bestMask
	return bestGrid, nil
}

func cloneGrid(src [][]bool) [][]bool {
	out := make([][]bool, len(src))
	for y := range src {
		row := make([]bool, len(src[y]))
		copy(row, src[y])
		out[y] = row
	}
	return out
}

func applyMask(grid, fixed [][]bool, mask int) {
	size := len(grid)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if fixed[y][x] {
				continue
			}
			inv := false
			switch mask {
			case 0:
				inv = (x+y)%2 == 0
			case 1:
				inv = y%2 == 0
			case 2:
				inv = x%3 == 0
			case 3:
				inv = (x+y)%3 == 0
			case 4:
				inv = (y/2+x/3)%2 == 0
			case 5:
				inv = ((x*y)%2+(x*y)%3) == 0
			case 6:
				inv = (((x*y)%2)+((x*y)%3))%2 == 0
			case 7:
				inv = (((x+y)%2)+((x*y)%3))%2 == 0
			}
			if inv {
				grid[y][x] = !grid[y][x]
			}
		}
	}
}

func formatInfoBits(mask int) uint32 {
	data := uint32(mask & 0x7)
	rem := data << 10
	for i := 14; i >= 10; i-- {
		if (rem & (1 << uint(i))) != 0 {
			rem ^= 0x537 << uint(i-10)
		}
	}
	return ((data << 10) | rem) ^ 0x5412
}

func versionInfoBits(version int) uint32 {
	data := uint32(version)
	rem := data << 12
	for i := 17; i >= 12; i-- {
		if (rem & (1 << uint(i))) != 0 {
			rem ^= 0x1F25 << uint(i-12)
		}
	}
	return (data << 12) | rem
}

func writeFormatBits(grid [][]bool, mask int) {
	size := len(grid)
	bits := formatInfoBits(mask)
	for i := 0; i <= 5; i++ {
		grid[i][8] = ((bits >> uint(i)) & 1) != 0
	}
	grid[7][8] = ((bits >> 6) & 1) != 0
	grid[8][8] = ((bits >> 7) & 1) != 0
	grid[8][7] = ((bits >> 8) & 1) != 0
	for i := 9; i < 15; i++ {
		grid[8][14-i] = ((bits >> uint(i)) & 1) != 0
	}
	for i := 0; i < 8; i++ {
		grid[8][size-1-i] = ((bits >> uint(i)) & 1) != 0
	}
	for i := 8; i < 15; i++ {
		grid[size-15+i][8] = ((bits >> uint(i)) & 1) != 0
	}
}

func penaltyScore(grid [][]bool) int {
	size := len(grid)
	score := 0
	for y := 0; y < size; y++ {
		run := 1
		for x := 1; x < size; x++ {
			if grid[y][x] == grid[y][x-1] {
				run++
			} else {
				if run >= 5 {
					score += 3 + (run - 5)
				}
				run = 1
			}
		}
		if run >= 5 {
			score += 3 + (run - 5)
		}
	}
	for x := 0; x < size; x++ {
		run := 1
		for y := 1; y < size; y++ {
			if grid[y][x] == grid[y-1][x] {
				run++
			} else {
				if run >= 5 {
					score += 3 + (run - 5)
				}
				run = 1
			}
		}
		if run >= 5 {
			score += 3 + (run - 5)
		}
	}
	for y := 0; y < size-1; y++ {
		for x := 0; x < size-1; x++ {
			v := grid[y][x]
			if grid[y][x+1] == v && grid[y+1][x] == v && grid[y+1][x+1] == v {
				score += 3
			}
		}
	}
	dark := 0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if grid[y][x] {
				dark++
			}
		}
	}
	total := size * size
	pct := dark * 100 / total
	diff := pct - 50
	if diff < 0 {
		diff = -diff
	}
	score += (diff / 5) * 10
	return score
}

func RenderQRSVG(text string) (string, error) {
	grid, err := encodeQRBytes([]byte(text))
	if err != nil {
		return "", err
	}
	size := len(grid)
	quiet := 4
	total := size + quiet*2
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, total, total))
	sb.WriteString(fmt.Sprintf(`<rect width="%d" height="%d" fill="#ffffff"/>`, total, total))
	sb.WriteString(`<path fill="#000000" d="`)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if grid[y][x] {
				sb.WriteString(fmt.Sprintf("M%d,%dh1v1h-1z", x+quiet, y+quiet))
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String(), nil
}

func RenderQRASCII(text string) (string, error) {
	grid, err := encodeQRBytes([]byte(text))
	if err != nil {
		return "", err
	}
	size := len(grid)
	quiet := 2
	var out bytes.Buffer
	for y := -quiet; y < size+quiet; y += 2 {
		for x := -quiet; x < size+quiet; x++ {
			top := x >= 0 && y >= 0 && x < size && y < size && grid[y][x]
			bot := x >= 0 && y+1 >= 0 && x < size && y+1 < size && grid[y+1][x]
			switch {
			case !top && !bot:
				out.WriteString("█")
			case top && !bot:
				out.WriteString("▄")
			case !top && bot:
				out.WriteString("▀")
			default:
				out.WriteString(" ")
			}
		}
		out.WriteByte('\n')
	}
	return out.String(), nil
}
