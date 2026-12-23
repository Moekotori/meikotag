# 音频标签和试听清单

共 236 个后缀。158 个至少有一种布局可以写入原文件，78 个使用同名 .meikotag 独立标签。全部后缀均已列出可尝试的试听方式。

按后缀查找，具体文件以打开后的布局检查为准。写入栏列出原文件可用的标签体系或字段。已有独立标签时继续使用它。若一次修改无法完整放入扩展格式，整次修改采用独立标签。

试听栏列出可尝试的解码方式。实际能否打开取决于文件的具体编码、版本和本机可用的工具。扫描和读取标签无需外部解码器。参阅[使用指南](../GUIDE.md#文件兼容与恢复)。

| 后缀 | 标签写入 | 试听 | 限制与说明 |
| --- | --- | --- | --- |
| .16sv | 曲名、艺人、备注、版权 | 内置 / FFmpeg |  |
| .2sf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .3g2 | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .3ga | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .3gp | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .669 | 曲名、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .8svx | 曲名、艺人、备注、版权 | 内置 / FFmpeg |  |
| .aa3 | ID3 | 内置 / vgmstream / FFmpeg |  |
| .aac | ID3 | 内置 / FFmpeg |  |
| .ac3 | 独立标签 | FFmpeg |  |
| .ac4 | 独立标签 | LibreMPEG | 需启用 AC-4 解码与重采样。支持的声道会混合为双声道 |
| .acm | 独立标签 | vgmstream / FFmpeg |  |
| .adts | ID3 | 内置 / FFmpeg |  |
| .adx | 独立标签 | 内置 / FFmpeg |  |
| .aea | 曲名 | FFmpeg |  |
| .aif | ID3 | 内置 / FFmpeg |  |
| .aifc | ID3 | 内置 / FFmpeg |  |
| .aiff | ID3 | 内置 / FFmpeg |  |
| .alac | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .alaw | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .alp | 独立标签 | 内置 / FFmpeg |  |
| .amf | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .amr | 独立标签 | FFmpeg |  |
| .ape | APEv2 | FFmpeg |  |
| .apm | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .asf | ASF 标签 | FFmpeg |  |
| .ast | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .at3 | RIFF+ID3 | vgmstream / FFmpeg |  |
| .at3p | RIFF+ID3 | vgmstream / FFmpeg |  |
| .at9 | RIFF+ID3 | vgmstream / FFmpeg |  |
| .atrac | RIFF+ID3 | vgmstream / FFmpeg |  |
| .atrac3 | RIFF+ID3 | vgmstream / FFmpeg |  |
| .au | 曲名、艺人、专辑、流派、日期、备注、版权、音轨号、歌词 | 内置 / FFmpeg |  |
| .aud | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .avr | 曲名 | 内置 |  |
| .awb | 独立标签 | FFmpeg |  |
| .ay | 艺人、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .bcstm | 独立标签 | vgmstream / FFmpeg |  |
| .bcwav | 独立标签 | vgmstream / FFmpeg |  |
| .bfstm | 独立标签 | vgmstream / FFmpeg |  |
| .bfwav | 独立标签 | vgmstream / FFmpeg |  |
| .bonk | ID3 | FFmpeg | 仅支持的 ID3 记录和可保留索引的布局 |
| .brstm | 独立标签 | vgmstream / FFmpeg |  |
| .brwav | 独立标签 | vgmstream / FFmpeg |  |
| .bw64 | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .bwav | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .bwf | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .c2 | 独立标签 | FFmpeg |  |
| .caf | CAF info | 内置 / FFmpeg | 支持文本和歌词，不写封面 |
| .cwav | 独立标签 | vgmstream / FFmpeg |  |
| .dbm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .dff | ID3 | 内置 | DSDIFF，含支持的 DST 压缩帧 |
| .digi | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .ds2 | 艺人、备注 | meiko-dss / LibreMPEG / FFmpeg | 按录音模式解码，仅常规 DSS 或 DS2 v3 文本区可写，Grundig 使用独立标签 |
| .dsd | 容器内 ID3 | 内置 | 仅在识别为 DSF 或 DFF 时写入文件。裸流使用独立标签，需设参数 |
| .dsdiff | ID3 | 内置 | DSDIFF，含支持的 DST 压缩帧 |
| .dsf | ID3 或 PSF 文本 | 内置 / ZXTune | DSD 用内置解码，Dreamcast 音源用 ZXTune |
| .dss | 艺人、备注 | meiko-dss / LibreMPEG / FFmpeg | 按录音模式解码，仅常规 DSS 或 DS2 v3 文本区可写，Grundig 使用独立标签 |
| .dtm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .dts | 独立标签 | FFmpeg |  |
| .dtshd | 备注 | FFmpeg | 带 DTSHDHDR 的容器可改 FILEINFO，裸流保留独立标签 |
| .dtshr | 备注 | FFmpeg | 带 DTSHDHDR 的容器可改 FILEINFO，裸流保留独立标签 |
| .dtsma | 备注 | FFmpeg | 带 DTSHDHDR 的容器可改 FILEINFO，裸流保留独立标签 |
| .eac3 | 独立标签 | FFmpeg |  |
| .ec3 | 独立标签 | FFmpeg |  |
| .emod | 曲名、艺人 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .f32be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .f32le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .f64be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .f64le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .far | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .fla | Vorbis Comment | 内置 / FFmpeg |  |
| .flac | Vorbis Comment | 内置 / FFmpeg |  |
| .fsb | 曲名 | 内置 / vgmstream / FFmpeg | 支持单曲音库曲名，按首条声音试听 |
| .fwav | 独立标签 | vgmstream / FFmpeg |  |
| .g711a | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .g711u | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .gbs | 曲名、艺人、版权 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .gdm | 曲名、艺人 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .gsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .gsm | 独立标签 | FFmpeg |  |
| .gym | 曲名、专辑、版权、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .hca | 备注 | vgmstream / FFmpeg | 支持未加密的头部备注区 |
| .hes | 独立标签 | FFmpeg / ZXTune | 不覆盖可能包含程序的存储区 |
| .ice | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .iff | 曲名、艺人、备注、版权 | 内置 / FFmpeg |  |
| .ilbc | 独立标签 | FFmpeg |  |
| .imf | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .ircam | 备注 | 内置 |  |
| .iso | 独立标签 | 内置 | 仅 SACD 的未加密 DSD 或 DST 音频区，整碟连续试听 |
| .it | 曲名、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .kss | 曲名 | FFmpeg / ZXTune | 只改有 INFO 名称区的单曲 KSSX |
| .kvag | 独立标签 | 内置 / FFmpeg |  |
| .la | RIFF+ID3 | LA | LA04 保留的 WAV 文本和 ID3 区。只改可核对长度与跳转表的文件 |
| .latm | 独立标签 | FFmpeg |  |
| .lc3 | 独立标签 | FFmpeg |  |
| .loas | 独立标签 | FFmpeg |  |
| .lpcm | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .m4a | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .m4b | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .m4p | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .m4r | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .mdl | 曲名、艺人 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .med | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mini2sf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minidsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minigsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minincsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minipsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minipsf1 | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minipsf2 | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .miniqsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | meiko-qsf | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minisnsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | meiko-snsf | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .minissf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .miniusf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .mka | Matroska 标签 | 内置 / FFmpeg | 未加密单音轨，MKA 可写封面 |
| .mlp | 独立标签 | FFmpeg |  |
| .mmd0 | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mmd1 | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mmd2 | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mmd3 | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mmf | 曲名、艺人、作词、作曲、编曲、版权 | 内置 / FFmpeg | 仅支持的采样音轨，不能合成所有铃声指令 |
| .mod | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mp1 | ID3 | FFmpeg |  |
| .mp2 | ID3 | FFmpeg |  |
| .mp3 | ID3 | 内置 / FFmpeg |  |
| .mp4 | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .mp4a | MP4 标签 | 内置 / FFmpeg | 未加密，按布局和编码处理。手机录音限单音轨、非分片 |
| .mpa | ID3 | FFmpeg |  |
| .mpc | APEv2 | FFmpeg |  |
| .mpga | ID3 | FFmpeg |  |
| .mptm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .msbc | 独立标签 | FFmpeg |  |
| .msf | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .mtm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mtn | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .mulaw | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .ncsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .nist | 曲名、艺人 | 内置 |  |
| .nsf | 曲名、艺人、版权 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .nsfe | 曲名、艺人、版权、编码者 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .nst | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .ofr | APEv2 | OptimFROG | 需 ofr，可独立解码的主文件 |
| .ofs | APEv2 | OptimFROG | 需 ofr，可独立解码的主文件 |
| .oga | Vorbis Comment | 内置 / FFmpeg |  |
| .ogg | Vorbis Comment | 内置 / FFmpeg |  |
| .okt | 独立标签 | FFmpeg / ZXTune | 保留乐器和采样名称 |
| .oma | ID3 | 内置 / vgmstream / FFmpeg |  |
| .omg | ID3 | 内置 / FFmpeg |  |
| .opus | Vorbis Comment | 内置 / FFmpeg |  |
| .pcm | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .psf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .psf1 | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .psf2 | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .psm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .ptm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .pvf | 独立标签 | 内置 |  |
| .qcp | 曲名、艺人、专辑、流派、日期、备注、版权、音轨号 | FFmpeg |  |
| .qoa | 独立标签 | 内置 / FFmpeg |  |
| .qsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | meiko-qsf | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .ra | 曲名、艺人、版权、备注 | FFmpeg | RealAudio 3 / 4 或支持的 RealMedia 内容信息区 |
| .raw | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .rf64 | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .rifx | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .rk | APEv2 | FFmpeg |  |
| .rka | APEv2 | FFmpeg |  |
| .rm | 曲名、艺人、版权、备注 | FFmpeg | RealAudio 3 / 4 或支持的 RealMedia 内容信息区 |
| .rsd | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .rso | 独立标签 | 内置 |  |
| .rwav | 独立标签 | vgmstream / FFmpeg |  |
| .s16be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s16le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s24be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s24le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s32be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s32le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s3m | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .s64be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s64le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .s8 | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .sap | 曲名、艺人、日期 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .sbc | 独立标签 | FFmpeg |  |
| .sdx | 曲名 | 内置 |  |
| .sf | 备注 | 内置 |  |
| .shn | 独立标签 | FFmpeg |  |
| .sid | 曲名、艺人、版权 | ZXTune | 按文件记录，取可用的首曲 |
| .smaf | 曲名、艺人、作词、作曲、编曲、版权 | 内置 / FFmpeg | 仅支持的采样音轨，不能合成所有铃声指令 |
| .snd | 曲名、艺人、专辑、流派、日期、备注、版权、音轨号、歌词 | 内置 / FFmpeg |  |
| .sndf | 备注 | 内置 |  |
| .snsf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | meiko-snsf | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .sox | 备注 | 内置 |  |
| .spc | 曲名、专辑、艺人、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .spdif | 独立标签 | FFmpeg |  |
| .sph | 曲名、艺人 | 内置 |  |
| .sphere | 曲名、艺人 | 内置 |  |
| .spx | Vorbis Comment | FFmpeg |  |
| .ssf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .stm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .stx | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .tak | APEv2 | FFmpeg |  |
| .thd | 独立标签 | FFmpeg |  |
| .truehd | 独立标签 | FFmpeg |  |
| .tta | ID3 | FFmpeg |  |
| .tun | 独立标签 | 内置 / vgmstream / FFmpeg |  |
| .u16be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u16le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u24be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u24le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u32be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u32le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u64be | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u64le | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .u8 | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .ulaw | 独立标签 | 内置，需设参数 | 无头 PCM，先指定采样率、声道和样本格式 |
| .ult | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .usf | 曲名、艺人、专辑、日期、作曲、版权、流派、备注、音轨号、编码者 | ZXTune | PSF 文本尾标。需要配套库时仅允许经校验的同目录引用 |
| .vag | 曲名 | 内置 / vgmstream / FFmpeg |  |
| .vgm | 曲名、原曲名、专辑、原专辑、游戏平台、原游戏平台、艺人、原艺人、日期、编码者、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .vgz | 曲名、原曲名、专辑、原专辑、游戏平台、原游戏平台、艺人、原艺人、日期、编码者、备注 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .voc | 备注 | 内置 / FFmpeg |  |
| .vorbis | Vorbis Comment | 内置 / FFmpeg |  |
| .vqf | 曲名、艺人、专辑、备注、版权 | FFmpeg |  |
| .w64 | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .wav | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .wave | ID3 / RIFF 文本 | 内置 / FFmpeg | 按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM |
| .weba | Matroska 标签 | 内置 / FFmpeg | 未加密单音轨，MKA 可写封面 |
| .webm | Matroska 标签 | 内置 / FFmpeg | 未加密单音轨，MKA 可写封面 |
| .wma | ASF 标签 | FFmpeg |  |
| .wow | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .wv | APEv2 | FFmpeg |  |
| .wve | 独立标签 | 内置 |  |
| .xm | 曲名 | FFmpeg / ZXTune | 按文件记录，取可用的首曲 |
| .xma | RIFF+ID3 | vgmstream / FFmpeg |  |
| .xma2 | RIFF+ID3 | vgmstream / FFmpeg |  |
| .xvag | 独立标签 | vgmstream / FFmpeg |  |
| .xwma | 曲名、艺人、专辑、流派、日期、备注、版权、音轨号 | vgmstream / FFmpeg |  |
