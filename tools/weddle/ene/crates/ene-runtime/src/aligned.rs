//! Minimal 64-byte-aligned owned buffer for activation arenas, state banks, and packed weights.
//!
//! Guarantees Cortex-A53 cache-line alignment on all architectures (x86_64, ARMv7 glibc/musl,
//! AArch64) with safe slice access and deterministic deallocation.

use core::marker::PhantomData;
use core::ops::{Deref, DerefMut};
use core::ptr::NonNull;
use std::alloc::{alloc_zeroed, dealloc, handle_alloc_error, Layout};

/// Alignment enforced for all backing buffers (`64 B` = 1 Cortex-A53 cache line).
pub const BUF_ALIGN: usize = 64;

/// Marker trait for `Copy + Default` POD types where an all-zero byte pattern is a valid value.
///
/// # Safety
/// Implementors must guarantee that `size_of::<Self>()` zero bytes represent a valid, initialized
/// instance of `Self` with no invalid bit patterns or drop glue.
pub unsafe trait PodZero: Copy + Default {}

unsafe impl PodZero for f32 {}
unsafe impl PodZero for f64 {}
unsafe impl PodZero for i8 {}
unsafe impl PodZero for u8 {}
unsafe impl PodZero for i16 {}
unsafe impl PodZero for u16 {}
unsafe impl PodZero for i32 {}
unsafe impl PodZero for u32 {}
unsafe impl PodZero for i64 {}
unsafe impl PodZero for u64 {}
unsafe impl PodZero for usize {}

/// A contiguous, zero-initialized, 64-byte-aligned buffer of [`PodZero`] elements.
pub struct AlignedBuf<T: PodZero> {
    ptr: NonNull<T>,
    len: usize,
    layout: Layout,
    _marker: PhantomData<T>,
}

// Safety: `AlignedBuf<T>` owns its heap allocation exclusively, identical to `Box<[T]>`.
unsafe impl<T: PodZero + Send> Send for AlignedBuf<T> {}
unsafe impl<T: PodZero + Sync> Sync for AlignedBuf<T> {}

impl<T: PodZero> AlignedBuf<T> {
    /// Allocates a zeroed 64-byte-aligned buffer holding `len` elements of `T`.
    pub fn zeroed(len: usize) -> Self {
        let elem_size = core::mem::size_of::<T>();
        let align = BUF_ALIGN.max(core::mem::align_of::<T>());
        if elem_size == 0 {
            assert!(len <= isize::MAX as usize, "AlignedBuf ZST length overflow");
            let layout = Layout::from_size_align(0, align).expect("valid ZST layout");
            return Self {
                ptr: NonNull::dangling(),
                len,
                layout,
                _marker: PhantomData,
            };
        }
        let size = elem_size
            .checked_mul(len)
            .expect("AlignedBuf size overflow");
        if size == 0 {
            let layout = Layout::from_size_align(0, align).expect("valid empty layout");
            return Self {
                ptr: NonNull::dangling(),
                len: 0,
                layout,
                _marker: PhantomData,
            };
        }
        let layout = Layout::from_size_align(size, align).expect("valid aligned layout");
        // Safety: `size > 0`, `align` is a power of two >= `align_of::<T>()`, and `T: PodZero`
        // guarantees all-zero bytes are valid for `T`.
        let raw = unsafe { alloc_zeroed(layout) };
        let Some(non_null) = NonNull::new(raw.cast::<T>()) else {
            handle_alloc_error(layout);
        };
        Self {
            ptr: non_null,
            len,
            layout,
            _marker: PhantomData,
        }
    }

    #[inline]
    pub fn len(&self) -> usize {
        self.len
    }

    #[inline]
    pub fn is_empty(&self) -> bool {
        self.len == 0
    }

    #[inline]
    pub fn as_slice(&self) -> &[T] {
        if self.len == 0 {
            &[]
        } else {
            // Safety: `ptr` is valid, aligned (or dangling for ZSTs), and uniquely owned for `len` elements.
            unsafe { core::slice::from_raw_parts(self.ptr.as_ptr(), self.len) }
        }
    }

    #[inline]
    pub fn as_mut_slice(&mut self) -> &mut [T] {
        if self.len == 0 {
            &mut []
        } else {
            // Safety: `&mut self` guarantees exclusive access to `len` initialized elements.
            unsafe { core::slice::from_raw_parts_mut(self.ptr.as_ptr(), self.len) }
        }
    }

    /// Fills every element with `T::default()` (all zeros).
    #[inline]
    pub fn zero_fill(&mut self) {
        self.as_mut_slice().fill(T::default());
    }
}

impl<T: PodZero> Deref for AlignedBuf<T> {
    type Target = [T];

    #[inline]
    fn deref(&self) -> &[T] {
        self.as_slice()
    }
}

impl<T: PodZero> DerefMut for AlignedBuf<T> {
    #[inline]
    fn deref_mut(&mut self) -> &mut [T] {
        self.as_mut_slice()
    }
}

impl<T: PodZero> Drop for AlignedBuf<T> {
    fn drop(&mut self) {
        if self.layout.size() > 0 {
            // Safety: `self.ptr` was allocated with `self.layout` by `alloc_zeroed`.
            unsafe {
                dealloc(self.ptr.as_ptr().cast::<u8>(), self.layout);
            }
        }
    }
}
