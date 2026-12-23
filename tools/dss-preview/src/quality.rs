//! Version 7 can have extra header blocks. QP uses 56-byte frames,
//! QP7 also has 12-byte records. Both may straddle a block boundary.
use crate::audio::{BLOCK, Output, Result};
use dss_codec::codec::ds2_qp::Ds2QpDecoder;
use dss_codec::demux::ds2::Ds2Qp7Segment;
use std::io::{Read, Seek, SeekFrom, Write};

const PAYLOAD: usize = BLOCK - 6;

pub(crate) fn audio_start(input: &mut (impl Seek + Read), blocks: usize) -> Result<usize> {
    input.seek(SeekFrom::Start(BLOCK as u64))?;
    let mut block = [0; BLOCK];
    let mut streak = 0;
    let mut best = 0;
    let mut start = None;
    for i in 1..blocks.min(129) {
        input.read_exact(&mut block)?;
        if matches!(block[..6], [0x0f, _, 1..=255, 0xff, 0..=3 | 6 | 7, 0xff]) {
            streak += 1;
            if streak > best {
                best = streak;
                start = Some(i + 1 - streak);
            }
            if streak == 4 {
                break;
            }
        } else {
            streak = 0;
        }
    }
    start.ok_or_else(|| "cannot locate recording blocks".into())
}

pub(crate) fn decode<W: Write>(
    mut input: impl Read,
    blocks: usize,
    mode: u8,
    sink: &mut Output<W>,
) -> Result<()> {
    let mut decoder = Ds2QpDecoder::new();
    let mut current = [0; BLOCK];
    let mut next = [0; BLOCK];
    input.read_exact(&mut current)?;
    let mut joined = [0; PAYLOAD * 2];
    let mut carry = Some(0);
    for i in 0..blocks {
        joined[..PAYLOAD].copy_from_slice(&current[6..]);
        let limit = if i + 1 < blocks {
            input.read_exact(&mut next)?;
            joined[PAYLOAD..].copy_from_slice(&next[6..]);
            2 * PAYLOAD
        } else {
            PAYLOAD
        };
        let count = usize::from(current[2]);
        let offset = (usize::from(current[1]) * 2).saturating_sub(6);
        let end = if count == 0 {
            decoder.reset_state();
            0
        } else if mode == 6 {
            if carry != Some(offset) {
                decoder.reset_state();
            }
            let end = offset + count * 56;
            if end > limit {
                return Err("truncated QP frame".into());
            }
            sink.send(&decoder.decode_all_frames(&joined[offset..end], count))?;
            end
        } else {
            let mut pos = carry.unwrap_or(0).max(offset);
            let mut records = Vec::with_capacity(count);
            for _ in 0..count {
                if pos + 2 > limit {
                    return Err("missing QP7 selector".into());
                }
                let length = if joined[pos + 1] & 0x80 == 0 { 12 } else { 56 };
                if pos + length > limit {
                    return Err("truncated QP7 frame".into());
                }
                records.push(joined[pos..pos + length].to_vec());
                pos += length;
            }
            let segment = Ds2Qp7Segment {
                records,
                total_frames: count,
                reset_before: false,
            };
            sink.send(&decoder.decode_qp7_segments(&[segment]))?;
            pos
        };
        // Ending before the boundary is a cut even if the next block
        // declares offset zero. Exact alignment is a continuous stream.
        carry = end.checked_sub(PAYLOAD);
        std::mem::swap(&mut current, &mut next);
    }
    Ok(())
}
