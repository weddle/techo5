#ifndef ECHO_ENE_H
#define ECHO_ENE_H

#include <stdbool.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* All pointers must be valid and non-null. One serialized handle per stream. */
typedef struct EchoEne EchoEne;

/* UTF-8 plan directory; false = Dot 2 Odyssey, true = Show 8 Computer.
 * On a missing, invalid or incompatible plan this returns NULL. */
EchoEne *ene_open(const char *directory, bool crown);

/* Exactly 320 mono signed samples at 16 kHz. Result: [0,1] score, -1 if no
 * decision yet, -2 on failure (close the handle). lag is in samples, or -1
 * if no alignment was produced. No input pointers are retained. */
float ene_feed(EchoEne *handle, const int16_t samples[320], int32_t *lag);

/* Close each successfully opened handle exactly once. */
void ene_close(EchoEne *handle);

#ifdef __cplusplus
}
#endif
#endif
