// No verified port bearings. Estimate delays relative to MIC 0.
// The search bound is a processing limit, not a physical measurement.
const Profile selected = {
    .board = CROWN, .reference = SOFTWARE,
    .mics = 4, .anchor = 0, .lag = 8,
    .trim = {1, 1, 1, 1},
    .step = 0.59f, .residual_floor = 0.45f, .gain = 8
};
