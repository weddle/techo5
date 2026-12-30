// Show 5 Gen 1: two microphones, then two software playback references.
// Lag is a search bound, not a claim about the physical mic spacing.
const Profile selected = {
    .board = CHECKERS, .reference = SOFTWARE,
    .mics = 2, .anchor = 0, .lag = 8,
    .trim = {1, 1},
    .step = 0.5f, .residual_floor = 0.45f, .gain = 8
};
