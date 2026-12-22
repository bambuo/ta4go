package ta

import (
	"math"
	"slices"
)

const MinRedundancySamples = 30

type redundancySource struct {
	name string
	x    Indicator
	view RedundancyView
}

type redundancySamples struct {
	start, end, count int
	columns           [][]float64
}

func readRedundancy(s *Series, sources []redundancySource) redundancySamples {
	r := redundancySamples{start: -1, end: -1, columns: make([][]float64, len(sources))}
	first := 0
	for _, src := range sources {
		if src.x.unstable >= s.Len() {
			return r
		}
		begin := src.x.unstable
		if src.view != LevelView {
			begin++
		}
		first = max(first, begin)
	}
	if first >= s.Len() {
		return r
	}
	// 每次只重算一列，避免大规模扫描同时保留全部重算序列。
	validRows := make([]int, s.Len()-first)
	for i := range validRows {
		validRows[i] = first + i
	}
	for j, src := range sources {
		start := first
		if src.view != LevelView {
			start--
		}
		if start > 0 && src.x.replay != nil {
			src.x.values = src.x.replay(start)
		}
		col := make([]float64, s.Len()-first)
		r.columns[j] = col
		next := validRows[:0]
		for _, i := range validRows {
			cur := src.x.Value(i)
			var v float64
			switch src.view {
			case LevelView:
				v = cur.Float64()
			case ChangeView:
				prev := src.x.Value(i - 1)
				if cur.IsDouble() != prev.IsDouble() {
					v = cur.SubExact(prev).Float64()
				} else {
					v = cur.Sub(prev).Float64()
				}
			case LogChangeView:
				v = cur.LogChangeFloat64(src.x.Value(i - 1))
			}
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			col[i-first] = v
			next = append(next, i)
		}
		validRows = next
		if len(validRows) == 0 {
			return redundancySamples{start: -1, end: -1, columns: make([][]float64, len(sources))}
		}
	}
	// 统一压缩各列，确保两两相关和联合拟合使用相同的时间样本。
	r.start, r.end, r.count = validRows[0], s.Len()-1, len(validRows)
	for j, col := range r.columns {
		if len(validRows) != len(col) {
			for pos, i := range validRows {
				col[pos] = col[i-first]
			}
		}
		r.columns[j] = col[:r.count]
	}
	return r
}

func floatMatrix(rows, cols int) [][]float64 {
	out := make([][]float64, rows)
	data := make([]float64, rows*cols)
	for i := range rows {
		out[i] = data[i*cols : (i+1)*cols : (i+1)*cols]
	}
	return out
}

// 以首值为基准，按二的整数次幂缩放，避免大数相乘溢出或微小差值被吞掉。
func centerColumn(values []float64) ([]float64, float64) {
	anchor := values[0]
	scale := 0.0
	for _, v := range values {
		scale = max(scale, math.Abs(v-anchor))
	}
	overflow := math.IsInf(scale, 0)
	if overflow {
		scale = 0
		for _, v := range values {
			scale = max(scale, math.Abs(v))
		}
	}
	if scale == 0 {
		scale = 1
	} else {
		scale = math.Ldexp(1, max(-1023, math.Ilogb(scale)))
	}
	offsets := make([]float64, len(values))
	sum := 0.0
	for i, v := range values {
		x := (v - anchor) / scale
		if overflow {
			x = v/scale - anchor/scale
		}
		offsets[i] = x
		sum += x
	}
	mean := sum / float64(len(values))
	squares := 0.0
	for i, x := range offsets {
		d := x - mean
		offsets[i] = d
		squares += float64(d * d)
	}
	return offsets, math.Sqrt(squares)
}

func (r redundancySamples) correlations(first, end int) [][]float64 {
	n := len(r.columns)
	matrix := floatMatrix(n, n)
	if end-first < MinRedundancySamples {
		for _, row := range matrix {
			for j := range row {
				row[j] = math.NaN()
			}
		}
		return matrix
	}
	centered := make([][]float64, n)
	spread := make([]float64, n)
	for i, c := range r.columns {
		centered[i], spread[i] = centerColumn(c[first:end])
	}
	for i, a := range centered {
		for j := i; j < n; j++ {
			b := centered[j]
			var v float64
			switch {
			case !(spread[i] > 0 && spread[j] > 0):
				v = math.NaN()
			case i == j || slices.EqualFunc(a, b, func(x, y float64) bool { return math.Float64bits(x) == math.Float64bits(y) }):
				v = 1
			case slices.EqualFunc(a, b, func(x, y float64) bool { return x == -y }):
				v = -1
			default:
				for k, x := range a {
					v += float64(x * b[k])
				}
				v = min(1, max(-1, v/spread[i]/spread[j]))
			}
			matrix[i][j], matrix[j][i] = v, v
		}
	}
	return matrix
}

// fitShare 在相关矩阵上进行带列主元选择的消元。跳过线性相关的列，并返回有效秩。
func fitShare(matrix [][]float64, target int, predictors []int) (float64, int) {
	if math.IsNaN(matrix[target][target]) {
		return math.NaN(), 0
	}
	usable := make([]int, 0, len(predictors))
	for _, j := range predictors {
		if !math.IsNaN(matrix[j][j]) {
			usable = append(usable, j)
		}
	}
	n := len(usable)
	if n == 0 {
		return 0, 0
	}
	system := floatMatrix(n, n+1)
	for i, a := range usable {
		for j, b := range usable {
			system[i][j] = matrix[a][b]
		}
		system[i][n] = matrix[a][target]
	}
	pivots := make([]int, 0, n)
	for col := range n {
		row := len(pivots)
		pivot := row
		for i := row + 1; i < n; i++ {
			if math.Abs(system[i][col]) > math.Abs(system[pivot][col]) {
				pivot = i
			}
		}
		if math.Abs(system[pivot][col]) < 1e-12 {
			continue
		}
		system[row], system[pivot] = system[pivot], system[row]
		for i, other := range system {
			if i == row || other[col] == 0 {
				continue
			}
			factor := other[col] / system[row][col]
			for k := col; k <= n; k++ {
				other[k] -= float64(factor * system[row][k])
			}
		}
		pivots = append(pivots, col)
	}
	share := 0.0
	for row, col := range pivots {
		coefficient := system[row][n] / system[row][col]
		share += float64(coefficient * matrix[usable[col]][target])
	}
	return min(1, max(0, share)), len(pivots)
}

type redundancyPeriod struct {
	matrix [][]float64
	size   int
}

func (r redundancySamples) periods(blocks int, whole [][]float64) []redundancyPeriod {
	if r.count/blocks < MinRedundancySamples {
		return nil
	}
	if blocks == 1 {
		return []redundancyPeriod{{whole, r.count}}
	}
	periods := make([]redundancyPeriod, blocks)
	start := 0
	for i := range periods {
		end := int(int64(r.count) * int64(i+1) / int64(blocks))
		periods[i] = redundancyPeriod{r.correlations(start, end), end - start}
		start = end
	}
	return periods
}

func worstShare(periods []redundancyPeriod, target int, predictors []int) float64 {
	if len(periods) == 0 {
		return math.NaN()
	}
	worst := math.Inf(1)
	for _, period := range periods {
		share, rank := fitShare(period.matrix, target, predictors)
		freedom := period.size - rank - 1
		if freedom < 1 || math.IsNaN(share) {
			return math.NaN()
		}
		adjusted := 1 - (1-share)*float64(period.size-1)/float64(freedom)
		worst = min(worst, adjusted)
	}
	return worst
}
