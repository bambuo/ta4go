package ta

import "math"

var gammaLanczosCoefficients = [...]float64{
	0.9999999999999971, 57.15623566586292, -59.59796035547549, 14.136097974741746,
	-0.4919138160976202, 3.399464998481189e-5, 4.652362892704858e-5, -9.837447530487956e-5,
	1.580887032249125e-4, -2.1026444172410488e-4, 2.1743961811521265e-4, -1.643181065367639e-4,
	8.441822398385275e-5, -2.6190838401581408e-5, 3.6899182659531625e-6,
}

func gammaLanczos(x float64) float64 {
	sum := 0.0
	for i := len(gammaLanczosCoefficients) - 1; i > 0; i-- {
		sum += gammaLanczosCoefficients[i] / (x + float64(i))
	}
	return sum + gammaLanczosCoefficients[0]
}

func gammaHorner(t, previous, constant float64) float64 {
	return constant + elliottStrictMul(t, previous)
}

func gammaInvGamma1pm1(x float64) float64 {
	t := x
	if x > 0.5 {
		t = (x - 0.5) - 0.5
	}
	if t < 0 {
		p := gammaHorner(t, 6.247308301164655e-9, 6.116095104481416e-9)
		q := 1.9575583661463974e-10
		q = gammaHorner(t, q, -6.077618957228252e-8)
		q = gammaHorner(t, q, 9.926418406727737e-7)
		q = gammaHorner(t, q, -6.4304548177935305e-6)
		q = gammaHorner(t, q, -8.514194324403149e-6)
		q = gammaHorner(t, q, 4.939449793824468e-4)
		q = gammaHorner(t, q, 0.026620534842894922)
		q = gammaHorner(t, q, 0.203610414066807)
		q = gammaHorner(t, q, 1)
		c := -2.056338416977607e-7 + elliottStrictMul(t, p/q)
		c = gammaHorner(t, c, 1.133027231981696e-6)
		c = gammaHorner(t, c, -1.2504934821426706e-6)
		c = gammaHorner(t, c, -2.013485478078824e-5)
		c = gammaHorner(t, c, 1.280502823881162e-4)
		c = gammaHorner(t, c, -2.1524167411495098e-4)
		c = gammaHorner(t, c, -0.0011651675918590652)
		c = gammaHorner(t, c, 0.0072189432466631)
		c = gammaHorner(t, c, -0.009621971527876973)
		c = gammaHorner(t, c, -0.04219773455554433)
		c = gammaHorner(t, c, 0.16653861138229148)
		c = gammaHorner(t, c, -0.04200263503409524)
		c = gammaHorner(t, c, -0.6558780715202539)
		c = gammaHorner(t, c, -0.42278433509846713)
		if x > 0.5 {
			return elliottStrictMul(t, c) / x
		}
		return elliottStrictMul(x, (c+0.5)+0.5)
	}
	p := 4.343529937408594e-15
	p = gammaHorner(t, p, -1.2494415722763663e-13)
	p = gammaHorner(t, p, 1.5728330277104463e-12)
	p = gammaHorner(t, p, 4.686843322948848e-11)
	p = gammaHorner(t, p, 6.820161668496171e-10)
	p = gammaHorner(t, p, 6.8716741130671986e-9)
	p = gammaHorner(t, p, 6.116095104481416e-9)
	q := 2.6923694661863613e-4
	q = gammaHorner(t, q, 0.004956830093825887)
	q = gammaHorner(t, q, 0.054642130860422966)
	q = gammaHorner(t, q, 0.3056961078365221)
	q = gammaHorner(t, q, 1)
	c := -2.056338416977607e-7 + elliottStrictMul(t, p/q)
	c = gammaHorner(t, c, 1.133027231981696e-6)
	c = gammaHorner(t, c, -1.2504934821426706e-6)
	c = gammaHorner(t, c, -2.013485478078824e-5)
	c = gammaHorner(t, c, 1.280502823881162e-4)
	c = gammaHorner(t, c, -2.1524167411495098e-4)
	c = gammaHorner(t, c, -0.0011651675918590652)
	c = gammaHorner(t, c, 0.0072189432466631)
	c = gammaHorner(t, c, -0.009621971527876973)
	c = gammaHorner(t, c, -0.04219773455554433)
	c = gammaHorner(t, c, 0.16653861138229148)
	c = gammaHorner(t, c, -0.04200263503409524)
	c = gammaHorner(t, c, -0.6558780715202539)
	c = gammaHorner(t, c, 0.5772156649015329)
	if x > 0.5 {
		return elliottStrictMul(t/x, (c-0.5)-0.5)
	}
	return elliottStrictMul(x, c)
}

func gammaLogGamma1p(x float64) float64 {
	return -forecastFastLog1p(gammaInvGamma1pm1(x))
}

// forecastGammaLog 复现 Commons Math 3.6.1 Gamma.logGamma。
func forecastGammaLog(x float64) float64 {
	if math.IsNaN(x) || x <= 0 {
		return math.NaN()
	}
	if x < 0.5 {
		return gammaLogGamma1p(x) - forecastFastLog(x)
	}
	if x <= 2.5 {
		return gammaLogGamma1p((x - 0.5) - 0.5)
	}
	if x <= 8 {
		i := int(math.Floor(x - 1.5))
		prod := 1.0
		for k := 1; k <= i; k++ {
			prod *= x - float64(k)
		}
		return forecastFastLog(prod) + gammaLogGamma1p(x-float64(i+1))
	}
	lanczos := gammaLanczos(x)
	t := (x + 4.7421875) + 0.5
	return elliottStrictMul(x+0.5, forecastFastLog(t)) - t + 0.9189385332046727 + forecastFastLog(lanczos/x)
}
