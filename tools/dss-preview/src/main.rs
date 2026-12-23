#![forbid(unsafe_code)]

mod audio;
mod quality;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = std::env::args_os().skip(1);
    let path = args.next().ok_or("missing recording")?;
    let start = args.next().ok_or("missing start frame")?;
    let start = start.to_str().ok_or("invalid start frame")?.parse()?;
    let file = std::fs::File::open(path)?;
    audio::render(file, start, std::io::stdout().lock())
}
