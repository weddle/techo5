#include "dsp.h"

// Choose a physical board at build time. ASP1 carries no board identity.
#ifndef BOARD_PROFILE
#error "Select an explicit board using the standalone Makefile"
#endif
#include BOARD_PROFILE

bool valid_profile(const Profile *p)
{
    if (!p || !(p->step > 0 && p->step <= 0.8f &&
                p->residual_floor >= 0.2f && p->residual_floor <= 1 &&
                p->gain >= 1 && p->gain <= 32))
        return false;
    switch (p->board) {
    case BISCUIT:
        if (p->reference != LOOPBACK || p->mics != 7 || p->anchor != 6 ||
            p->lag != 2 || p->radius_mm != 36 || p->bearing != 108)
            return false;
        break;
    case RADAR:
        if (p->reference != SOFTWARE || p->mics != 7 || p->anchor != 6 ||
            p->lag != 2 || p->radius_mm != 36 || p->bearing != 150)
            return false;
        break;
    case CHECKERS:
    case CROWN:
    case CRUMPET:
        if (p->reference != (p->board == CRUMPET ? PAIRED : SOFTWARE) ||
            p->mics != (p->board == CHECKERS ? 2 : 4) || p->anchor != 0 ||
            p->lag < 1 || p->lag > MAX_LAG || p->radius_mm != 0 || p->bearing != 0)
            return false;
        break;
    default:
        return false;
    }
    for (int m = 0; m < MICS; ++m) {
        if (m < p->mics ? !(p->trim[m] >= 0.5f && p->trim[m] <= 2) : p->trim[m] != 0)
            return false;
    }
    return true;
}
