package ta

import "testing"

// 期望序列按确定性混合算法预先算出，连续调用覆盖二次幂上界和拒绝采样。
func TestSplitRandomSampling(t *testing.T) {
	bounds := []int{1, 4, 15, 1073741825, 2147483647, 21, 31, 5, 32, 7, 3, 1073741825, 1073741825, 4, 1, 2}
	for seed, want := range map[int64][]int{
		42:    {0, 1, 6, 95458856, 1373018519, 6, 4, 0, 30, 1, 2, 177078128, 1065343553, 1, 0, 0},
		-4387: {0, 1, 4, 784282512, 595161828, 19, 23, 2, 9, 1, 1, 677499025, 643597289, 1, 0, 0},
		0:     {0, 1, 12, 86017789, 751831786, 17, 16, 3, 19, 5, 2, 437506862, 391297990, 0, 0, 1},
	} {
		rng := splitRandom(seed)
		for i, bound := range bounds {
			if v := rng.index(bound); v != want[i] {
				t.Fatalf("种子 %d 第 %d 次抽样得到 %d，预期 %d", seed, i+1, v, want[i])
			}
		}
	}
}
