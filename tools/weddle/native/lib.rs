//! Include both sets of unmangled C entry points in one static library.
//! Linking two Rust staticlibs separately would duplicate their runtimes.
extern crate echo_dsp;
extern crate echo_neural_engine;
