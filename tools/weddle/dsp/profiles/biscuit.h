// TECHO5 Dot beam.go coordinate frame, clockwise from beam zero.
// No per-unit measurements. Start with flat gains, including the center.
const Profile selected = {
    .board = BISCUIT, .reference = LOOPBACK,
    .mics = 7, .anchor = 6, .lag = 2,
    .radius_mm = 36, .bearing = 108,
    .trim = {1, 1, 1, 1, 1, 1, 1},
    .step = 0.59f, .residual_floor = 0.35f, .gain = 8
};
