//! A local, read-only bridge between the plain DSS codecs and a PCM pipe.
//! Validate block counts before announcing a length. Never allocate the
//! declared sample count or write a WAV next to the user's recording.
use dss_codec::streaming::StreamingDecoder;
use std::fs::File;
use std::io::{BufReader, BufWriter, Read, Seek, SeekFrom, Write};

use crate::quality;

pub(crate) type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;
pub(crate) const BLOCK: usize = 512;
const MAX_INPUT: u64 = 128 << 20;

pub(crate) struct Output<W: Write> {
    stream: BufWriter<W>,
    skip: u64,
    remaining: u64,
}

impl<W: Write> Output<W> {
    fn new(out: W, rate: u32, samples: u64, skip: u64) -> Result<Self> {
        if skip >= samples {
            return Err("no audio at the requested position".into());
        }
        let mut stream = BufWriter::new(out);
        let size = u32::try_from((samples - skip) * 2)?;
        let length = size.checked_add(36).ok_or("recording too long")?;
        stream.write_all(b"RIFF")?;
        stream.write_all(&length.to_le_bytes())?;
        stream.write_all(b"WAVEfmt \x10\0\0\0\x01\0\x01\0")?;
        stream.write_all(&rate.to_le_bytes())?;
        stream.write_all(&(rate * 2).to_le_bytes())?;
        stream.write_all(b"\x02\0\x10\0data")?;
        stream.write_all(&size.to_le_bytes())?;
        Ok(Self {
            stream,
            skip,
            remaining: samples,
        })
    }

    pub(crate) fn send(&mut self, samples: &[f64]) -> Result<()> {
        let count = samples.len() as u64;
        self.remaining = self.remaining.checked_sub(count).ok_or("excess samples")?;
        let skipped = self.skip.min(count);
        self.skip -= skipped;
        for &sample in &samples[usize::try_from(skipped)?..] {
            let value = sample.clamp(-32768.0, 32767.0) as i16;
            self.stream.write_all(&value.to_le_bytes())?;
        }
        Ok(())
    }

    fn finish(mut self) -> Result<()> {
        if self.remaining != 0 {
            return Err("recording ended early".into());
        }
        self.stream.flush()?;
        Ok(())
    }
}

pub(super) fn render(file: File, skip: u64, out: impl Write) -> Result<()> {
    let meta = file.metadata()?;
    if !meta.is_file() || meta.len() > MAX_INPUT || !meta.len().is_multiple_of(BLOCK as u64) {
        return Err("invalid recording length".into());
    }
    let blocks = usize::try_from(meta.len())? / BLOCK;
    render_stream(BufReader::with_capacity(32 * 1024, file), blocks, skip, out)
}

fn render_stream(
    mut input: impl Read + Seek,
    blocks: usize,
    skip: u64,
    out: impl Write,
) -> Result<()> {
    let mut head = [0u8; 2 * BLOCK];
    input.read_exact(&mut head)?;
    let ds2 = &head[1..4] == b"ds2";
    let header = match &head[..4] {
        b"\x02dss" | b"\x03dss" if head[0x2a4] == 0 => usize::from(head[0]),
        b"\x01ds2" | b"\x03ds2" => 3,
        b"\x07ds2" => quality::audio_start(&mut input, blocks)?,
        b"\x06dss" if blocks > 6 && blocks <= (1 << 20) / BLOCK => {
            // The Grundig implementation resamples the complete utterance.
            // Bound both its compressed buffer and its frame expansion.
            input.rewind()?;
            let mut decoder = StreamingDecoder::new();
            for i in 0..blocks {
                let mut block = [0; BLOCK];
                input.read_exact(&mut block)?;
                if i >= 6 && block[2] > 13 {
                    return Err("invalid Grundig block".into());
                }
                decoder.push(&block)?;
            }
            let pcm = decoder.finish()?;
            let mut sink = Output::new(out, 16000, pcm.len() as u64, skip)?;
            sink.send(&pcm)?;
            return sink.finish();
        }
        _ => return Err("unsupported recording".into()),
    };
    if blocks <= header {
        return Err("missing data blocks".into());
    }
    let start = (header * BLOCK) as u64;
    input.seek(SeekFrom::Start(start))?;
    let mut mode = None;
    let mut count = 0_u64;
    let mut block = [0; BLOCK];
    for _ in header..blocks {
        input.read_exact(&mut block)?;
        if block[2] == 0 {
            continue;
        }
        let kind = if ds2 { block[4] } else { 0 };
        let limit = match kind {
            0..=3 => 13,
            6 => 10,
            7 => 43,
            _ => return Err("unsupported block mode".into()),
        };
        if block[2] > limit || mode.is_some_and(|m| m != kind) {
            return Err("invalid block sequence".into());
        }
        mode = Some(kind);
        count += u64::from(block[2]);
    }
    let mode = mode.ok_or("no audio frames")?;
    if mode >= 6 {
        let mut sink = Output::new(out, 16000, count * 256, skip)?;
        input.seek(SeekFrom::Start(start))?;
        quality::decode(input, blocks - header, mode, &mut sink)?;
        return sink.finish();
    }
    let (rate, samples) = if ds2 { (12000, 288) } else { (11000, 264) };
    let mut sink = Output::new(out, rate, count * samples, skip)?;
    let mut decoder = StreamingDecoder::new();
    if ds2 {
        // Normalize the outer header for the streaming SP demuxer. The
        // audio blocks and their continuation flags stay byte-exact.
        input.seek(SeekFrom::Start(start))?;
        let mut init = [0; 4 * BLOCK];
        init[..4].copy_from_slice(b"\x03ds2");
        input.read_exact(&mut init[3 * BLOCK..])?;
        sink.send(&decoder.push(&init)?)?;
    } else {
        input.rewind()?;
    }
    let remaining = if ds2 { blocks - header - 1 } else { blocks };
    for _ in 0..remaining {
        input.read_exact(&mut block)?;
        sink.send(&decoder.push(&block)?)?;
    }
    sink.send(&decoder.finish()?)?;
    sink.finish()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Cursor;

    fn recording(magic: &[u8; 4], mode: u8, frames: &[(u8, u8)]) -> Vec<u8> {
        let start = match magic {
            b"\x02dss" => 2,
            b"\x07ds2" => 8,
            _ => 3,
        };
        let mut data = vec![0; (start + frames.len()) * BLOCK];
        data[..4].copy_from_slice(magic);
        for (i, (offset, count)) in frames.iter().enumerate() {
            let block = &mut data[(start + i) * BLOCK..][..BLOCK];
            block[..6].copy_from_slice(&[0x0f, *offset, *count, 0xff, mode, 0xff]);
            for (j, value) in block[6..].iter_mut().enumerate() {
                *value = ((13 * i + 29 * j) % 127) as u8;
            }
        }
        data
    }

    fn compare(data: &[u8]) -> Result<()> {
        let original = dss_codec::decode_to_buffer(data)?;
        let expected: Vec<_> = original
            .samples
            .iter()
            .flat_map(|v| (v.clamp(-32768.0, 32767.0) as i16).to_le_bytes())
            .collect();
        for skip in [0, 155, original.samples.len() - 5] {
            let mut wav = Vec::new();
            render_stream(Cursor::new(data), data.len() / BLOCK, skip as u64, &mut wav)?;
            assert_eq!(&wav[24..28], &original.native_rate.to_le_bytes());
            assert_eq!(
                &wav[40..44],
                &u32::try_from(expected.len() - skip * 2)?.to_le_bytes()
            );
            let different = wav[44..]
                .iter()
                .zip(&expected[skip * 2..])
                .position(|(a, b)| a != b);
            assert_eq!(
                different.map(|i| i / 2 + skip),
                None,
                "{:?}, skip {skip}",
                original.format
            );
            assert_eq!(wav.len() - 44, expected.len() - skip * 2);
        }
        Ok(())
    }

    #[test]
    fn standard_play_matches_batch() -> Result<()> {
        compare(&recording(b"\x03ds2", 0, &[(3, 12), (4, 11)]))?;
        compare(&recording(b"\x02dss", 0, &[(3, 7), (5, 11)]))
    }
    #[test]
    fn quality_play_across_blocks_and_cuts() -> Result<()> {
        compare(&recording(b"\x03ds2", 6, &[(3, 10), (30, 8), (3, 1)]))?;
        compare(&recording(
            b"\x07ds2",
            7,
            &[(3, 43), (8, 8), (3, 0), (3, 1)],
        ))
    }
    #[test]
    fn truncated_and_unknown_modes_are_refused() {
        for (mode, count) in [(6, 10), (7, 43), (5, 6), (0, 255)] {
            let data = recording(b"\x03ds2", mode, &[(3, count)]);
            assert!(render_stream(Cursor::new(&data), 4, 0, std::io::sink()).is_err());
        }
    }
}
