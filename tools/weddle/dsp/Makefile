# C owns the public stream API. Rust provides the beam and echo kernels.
BOARD ?= biscuit
OUT ?= build
CARGO ?= cargo
CFLAGS ?= -O3
COMPILE = $(CC) $(CPPFLAGS) $(CFLAGS) -std=c11 -ffp-contract=off -Iasp -UNDEBUG
RUST_AEC = -Decho_init=owner_echo_init -Dcancel_echo=owner_cancel_echo
LIBS = $(OUT)/cargo/release/libecho_dsp.a -lm -lpthread -ldl
HEADERS = asp/dsp.h asp/fft.h

.PHONY: all check check-biscuit check-crown kernels
all: $(OUT)/$(BOARD)/libecho_controller.a kernels

kernels:
	$(CARGO) build --release --locked --target-dir $(OUT)/cargo

$(OUT)/controller.o: asp/dsp.c $(HEADERS)
	mkdir -p $(@D)
	$(COMPILE) -DOWNER_BEAM $(RUST_AEC) -c $< -o $@

$(OUT)/%/profile.o: asp/profile.c profiles/%.h asp/dsp.h
	mkdir -p $(@D)
	$(COMPILE) -DBOARD_PROFILE='"../profiles/$*.h"' -c $< -o $@

$(OUT)/%/libecho_controller.a: $(OUT)/controller.o $(OUT)/%/profile.o
	$(AR) rcs $@ $^

$(OUT)/reference.o: asp/dsp.c $(HEADERS)
	mkdir -p $(@D)
	$(COMPILE) -DOWNER_BEAM -c $< -o $@

$(OUT)/candidate.o: asp/dsp.c $(HEADERS)
	mkdir -p $(@D)
	$(COMPILE) -DOWNER_BEAM $(RUST_AEC) -Ddsp_init=rust_init -Ddsp_reset=rust_reset \
		-Ddsp_process=rust_process -c $< -o $@

check: check-biscuit check-crown
check-biscuit check-crown: check-%: $(OUT)/%/libecho_controller.a $(OUT)/candidate.o $(OUT)/reference.o kernels
	$(COMPILE) tests/acoustic/check.c $< $(LIBS) -o $(OUT)/$*/acoustics
	$(OUT)/$*/acoustics
	$(COMPILE) tests/acoustic/aec_parity.c asp/echo.c $(OUT)/reference.o $(OUT)/candidate.o \
		$< $(LIBS) -o $(OUT)/$*/parity
	$(OUT)/$*/parity
