# Elliott research run: smoke

- The null band is a non-inferential reference band (member-level nearest-rank 2.5%-97.5% quantiles, equal weight per finite member); it is not a confidence interval.
- The rank is an empirical reference rank, (1 + count(null >= observed)) / (valid + 1); it is not a p-value.
- Rows are per partition; null members of different partitions are never pooled.

## Coverage

| dataset | asset | requested | effective | bars | status | message |
|---|---|---|---|---|---|---|
| smoke | SMOKE-SYN | 2020-01-01 to 2020-12-31 | 2020-01-01 to 2020-12-31 | 366 | complete |  |

## Comparisons

### smoke

| key | observed | n/d | null median | band 2.5%-97.5% | obs - median | rank | valid/requested | evidence |
|---|---|---|---|---|---|---|---|---|
| `smoke\|h1\|topology-only\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.1319 | 24/182 | 0.06044 | 0.01648 - 0.1044 | 0.07143 | 0.1111 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.533 | 97/182 | 0.6044 | 0.544 - 0.6813 | -0.07143 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9259 | - | 0.9337 | 0.9213 - 0.9388 | -0.007827 | 0.8889 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0.2283 | 21/92 | 0 | 0 - 0.1087 | 0.2283 | 0.1111 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|validation\|ambiguousRate\|b20` | 0.7717 | 71/92 | 1 | 0.8913 - 1 | -0.2283 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|validation\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 3/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9304 | - | 0.937 | 0.9341 - 0.9484 | -0.006593 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0.1413 | 13/92 | 0 | 0 - 0.1413 | 0.1413 | 0.2222 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|holdout\|ambiguousRate\|b20` | 0.8587 | 79/92 | 1 | 0.8587 - 1 | -0.1413 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|holdout\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 2/8 | trace captured |
| `smoke\|h1\|topology-only\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9203 | - | 0.9414 | 0.9341 - 0.9524 | -0.02106 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|topology-only\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|evidencePassRate\|b20` | 0 | 0/5 | 1 | 0 - 1 | -1 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|calibration\|jointPassRate\|b20` | 0 | 0/5 | 1 | 0 - 1 | -1 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave2-origin\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|evidencePassRate\|b20` | 0 | 0/5 | 1 | 0 - 1 | -1 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|calibration\|jointPassRate\|b20` | 0 | 0/5 | 1 | 0 - 1 | -1 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave3-not-shortest\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|evidencePassRate\|b20` | 0 | 0/5 | 0 | 0 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|calibration\|jointPassRate\|b20` | 0 | 0/5 | 0 | 0 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave4-nonoverlap\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|evidencePassRate\|b20` | 0 | 0/5 | 0 | 0 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|calibration\|jointPassRate\|b20` | 0 | 0/5 | 0 | 0 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|+wave5-divergence\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|completeOccupancyRate\|b20` | 0.02747 | 5/182 | 0.02747 | 0.01099 - 0.09341 | 0 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|ambiguousRate\|b20` | 0.5055 | 92/182 | 0.4725 | 0.3626 - 0.5879 | 0.03297 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|noMatchRate\|b20` | 0.06044 | 11/182 | 0.03297 | 0.01099 - 0.06044 | 0.02747 | 0.2222 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|confirmationLagBars\|b20` | 5 | - | 5 | 5 - 5 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|labelStabilityJaccard\|b20` | 0.9298 | - | 0.933 | 0.9202 - 0.9371 | -0.003197 | 0.7778 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|evidencePassRate\|b20` | 0 | 0/20 | 0.5 | 0.25 - 0.75 | -0.5 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|calibration\|jointPassRate\|b20` | 0 | 0/5 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|validation\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|validation\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|validation\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|validation\|labelStabilityJaccard\|b20` | 0.9551 | - | 0.9577 | 0.9527 - 0.9612 | -0.002564 | 0.6667 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|holdout\|completeOccupancyRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|holdout\|ambiguousRate\|b20` | 1 | 92/92 | 1 | 1 - 1 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|holdout\|noMatchRate\|b20` | 0 | 0/92 | 0 | 0 - 0 | 0 | 1 | 8/8 | trace captured |
| `smoke\|h2\|all-rules\|fractal-w5\|holdout\|labelStabilityJaccard\|b20` | 0.9511 | - | 0.9621 | 0.9496 - 0.9687 | -0.01099 | 0.7778 | 8/8 | trace captured |

107 unavailable or not-comparable row(s) omitted; see comparisons.csv.

## Run

- status: complete
- revision: e24e850aaefd3bece71841f8a4b0c493e2c637da
- worktree: dirty (sources may differ from the revision; results may not reproduce from it)
- fingerprint: 30ed19440090bc2ce613232c5c806242ed19f4f7ae9d536e25675ac3d6d1ec26
- trace mode: real

## Traces

- `traces/smoke-real.jsonl`

## Forward outcomes

Structural mode `all-rules`; invalidation `origin-pivot`; horizons are recipe settings, not tuned values. Resolved rate is success / resolved; bounds are success / prospective to (success + censored) / prospective. Events overlap, so no significance is computed; cohort columns are a non-overlapping sensitivity view. Per-partition rows and comparators are in `outcomes-summary.csv`.

| dataset | stream | h | enrolled | already resolved | success | invalidated/withdrawn | expired | censored | resolved rate | lower | upper | price events | mean raw | mean aligned | uncond. mean raw | cohort kept | cohort discarded |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| smoke | real | 5 | 41 | 0 | 0 | 7 | 31 | 3 | 0 | 0 | 0.07317 | 38 | 0.002416 | -0.07552 | 0.01133 | 32 | 9 |
| smoke | real | 20 | 41 | 0 | 0 | 19 | 17 | 5 | 0 | 0 | 0.1220 | 34 | 0.04959 | -0.08874 | 0.03016 | 15 | 26 |
| smoke | real | 60 | 41 | 0 | 1 | 30 | 4 | 6 | 0.02857 | 0.02439 | 0.1707 | 20 | 0.01820 | 0.04102 | 0.02586 | 6 | 35 |

Event lifecycles are in `events.jsonl`, per-horizon labels in `outcomes.csv`.

Inspect any key with `inspect target/elliott-research/smoke <key>`.
