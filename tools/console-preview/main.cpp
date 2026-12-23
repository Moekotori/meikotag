// Optional Windows PCM pipe. Build one executable per upstream decoder.
// Stdin consists of six little-endian uint32 values, followed by three
// bounded memory regions. No filenames or media tags reach either engine.
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <fcntl.h>
#include <io.h>
#include <vector>

#if defined(MEIKO_SNSF)
#undef NOMINMAX
#include "SNESSystem.h"
constexpr uint32_t rate = 32000;
#else
#include "qsound.h"
constexpr uint32_t rate = 24038;
#endif

using Bytes = std::vector<uint8_t>;

static bool read_block(Bytes& block) {
    return block.empty() || fread(block.data(), 1, block.size(), stdin) == block.size();
}

struct Output
#ifdef MEIKO_SNSF
    final : SNESSoundOut
#endif
{
    FILE* stream = nullptr;
    uint32_t remaining, skip, fade;
    bool failed = false, started = false;

    void write(const void* ptr, unsigned long bytes)
#ifdef MEIKO_SNSF
        override
#endif
    {
        uint32_t frames = bytes / 4;
        auto data = static_cast<const int16_t*>(ptr);
        const uint32_t discard = frames < skip ? frames : skip;
        frames -= discard;
        skip -= discard;
        if (frames > remaining) frames = remaining;
        if (!frames || failed) return;
        data += 2 * discard;
        if (!started) {
            unsigned char h[44] = {};
            const uint32_t size = remaining * 4, riff = size + 36, speed = rate * 4;
            memcpy(h, "RIFF", 4);
            memcpy(h + 4, &riff, 4);
            memcpy(h + 8, "WAVEfmt \x10\0\0\0\x01\0\x02\0", 16);
            memcpy(h + 24, &rate, 4);
            memcpy(h + 28, &speed, 4);
            memcpy(h + 32, "\x04\0\x10\0data", 8);
            memcpy(h + 40, &size, 4);
            if (fwrite(h, 1, 44, stream) != 44) { failed = true; return; }
            started = true;
        }
        if (remaining - frames < fade) {
            int16_t scratch[2048];
            while (frames) {
                const uint32_t n = frames < 1024 ? frames : 1024;
                for (uint32_t i = 0; i < n * 2; ++i) {
                    const uint32_t left = remaining - i / 2;
                    scratch[i] = left >= fade ? data[i] : int64_t(data[i]) * left / fade;
                }
                if (fwrite(scratch, 4, n, stream) != n) { failed = true; return; }
                remaining -= n;
                frames -= n;
                data += 2 * n;
            }
            return;
        }
        if (fwrite(data, 4, frames, stream) != frames) failed = true;
        remaining -= frames;
    }
};

int main() {
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
    uint32_t h[6];
    if (fread(h, 4, 6, stdin) != 6 || !h[3] || h[3] > 1800000 || h[5] > h[3]) return 1;
#ifdef MEIKO_SNSF
    if (h[0] < 0x8000 || h[0] > 0x800000 || h[1] > 0x20000 || h[2]) return 1;
#else
    if (h[0] < 0x8000 || h[0] > 0x100000 || !h[1] || h[1] > 0x1000000 ||
        (h[2] && h[2] != 11)) return 1;
#endif
    Bytes program(h[0]), samples(h[1]), options(h[2]);
    if (!read_block(program) || !read_block(samples) || !read_block(options)) return 1;
    const uint32_t frames = uint64_t(h[3]) * rate / 1000;
    if (h[4] >= frames) return 1;
    Output out;
    // Separate diagnostic output from the binary pipe before any engine
    // initialisation. Some builds print their memory map to stdout.
    out.stream = _fdopen(_dup(_fileno(stdout)), "wb");
    if (!out.stream || _dup2(_fileno(stderr), _fileno(stdout)) < 0) return 1;
    out.remaining = frames - h[4];
    out.skip = h[4];
    out.fade = uint64_t(h[5]) * rate / 1000;
#ifdef MEIKO_SNSF
    SNESSystem snes;
    snes.SoundInit(&out);
    if (!snes.Load(program.data(), h[0], samples.data(), h[1])) return 2;
    snes.SoundReset();
    unsigned stalled = 0;
    while (out.remaining && !out.failed) {
        const uint32_t before = out.skip + out.remaining;
        snes.CPULoop();
        if (before != out.skip + out.remaining) stalled = 0;
        else if (++stalled >= 120) return 3;
    }
#else
    if (qsound_init()) return 2;
    Bytes state(qsound_get_state_size());
    void* q = state.data();
    qsound_clear_state(q);
    if (!options.empty()) {
        // Pass only explicitly supplied playback parameters to the stock API.
        auto be = [&options](int first, int count) {
            uint32_t v = 0;
            for (int i = 0; i < count; ++i) v = (v << 8) | options[first + i];
            return v;
        };
        qsound_set_kabuki_key(q, be(0, 4), be(4, 4), be(8, 2), options[10]);
    }
    // The bank selector can address sixteen 16 KiB banks after the first
    // 32 KiB. Make absent banks silent, even for trimmed programs.
    if (program.size() < 0x48000) program.resize(0x48000);
    qsound_set_z80_rom(q, program.data(), static_cast<uint32_t>(program.size()));
    qsound_set_sample_rom(q, samples.data(), h[1]);
    while (out.remaining && !out.failed) {
        sint16 pcm[2048];
        uint32 n = 1024;
        if (qsound_execute(q, 0x7fffffff, pcm, &n) < 0 || !n || n > 1024) return 3;
        out.write(pcm, n * 4);
    }
#endif
    return out.failed || fclose(out.stream) ? 4 : 0;
}
