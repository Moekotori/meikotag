//go:build windows && cgo

package artwork

/*
#cgo LDFLAGS: -lole32 -lwindowscodecs -luuid
#define COBJMACROS
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <wincodec.h>

// Read the first IFD, just as the fallback decoder does. If WIC cannot
// identify the metadata, leave the original image to the fallback.
static int jpegOrientation(IWICBitmapFrameDecode *frame) {
    IWICMetadataQueryReader *reader = NULL;
    PROPVARIANT v;
    PropVariantInit(&v);
    int orientation = 0;
    if (FAILED(IWICBitmapFrameDecode_GetMetadataQueryReader(frame, &reader))) return 0;
    HRESULT hr = IWICMetadataQueryReader_GetMetadataByName(reader, L"/app1/ifd/{ushort=274}", &v);
    if (SUCCEEDED(hr) && v.vt == VT_UI2 && v.uiVal >= 1 && v.uiVal <= 8) {
        orientation = v.uiVal;
    } else if (hr == WINCODEC_ERR_PROPERTYNOTFOUND) {
        PropVariantClear(&v);
        if (SUCCEEDED(IWICMetadataQueryReader_GetMetadataByName(reader, L"/app1/ifd", &v))) orientation = 1;
    }
    PropVariantClear(&v);
    IWICMetadataQueryReader_Release(reader);
    return orientation;
}

// All COM references (including the stream over Go bytes) are released in
// this call on the same thread. Only the scaled pixels cross back to Go.
static int scaleJpeg(BYTE *src, UINT length, UINT sw, UINT sh, BYTE *out, UINT w, UINT h, int exif) {
    HRESULT init = CoInitializeEx(NULL, COINIT_MULTITHREADED);
    if (FAILED(init) && init != RPC_E_CHANGED_MODE) return 0;
    IWICImagingFactory *factory = NULL;
    IWICStream *stream = NULL;
    IWICBitmapDecoder *decoder = NULL;
    IWICBitmapFrameDecode *frame = NULL;
    IWICBitmapScaler *scaler = NULL;
    IWICBitmapSource *rgba = NULL;
    UINT a = 0, b = 0;
    int ok = 0;
    if (FAILED(CoCreateInstance(&CLSID_WICImagingFactory, NULL, CLSCTX_INPROC_SERVER, &IID_IWICImagingFactory, (void**)&factory))) goto done;
    if (FAILED(IWICImagingFactory_CreateStream(factory, &stream))) goto done;
    if (FAILED(IWICStream_InitializeFromMemory(stream, src, length))) goto done;
    if (FAILED(CoCreateInstance(&CLSID_WICJpegDecoder, NULL, CLSCTX_INPROC_SERVER, &IID_IWICBitmapDecoder, (void**)&decoder))) goto done;
    if (FAILED(IWICBitmapDecoder_Initialize(decoder, (IStream*)stream, WICDecodeMetadataCacheOnDemand))) goto done;
    if (FAILED(IWICBitmapDecoder_GetFrame(decoder, 0, &frame))) goto done;
    if (FAILED(IWICBitmapFrameDecode_GetSize(frame, &a, &b)) || a != sw || b != sh) goto done;
    int orientation = exif ? jpegOrientation(frame) : 1;
    if (!orientation) goto done;
    if (FAILED(IWICImagingFactory_CreateBitmapScaler(factory, &scaler))) goto done;
    if (FAILED(IWICBitmapScaler_Initialize(scaler, (IWICBitmapSource*)frame, w, h, WICBitmapInterpolationModeFant))) goto done;
    if (FAILED(WICConvertBitmapSource(&GUID_WICPixelFormat32bppRGBA, (IWICBitmapSource*)scaler, &rgba))) goto done;
    if (SUCCEEDED(IWICBitmapSource_CopyPixels(rgba, NULL, w*4, w*h*4, out))) ok = orientation;
done:
    if (rgba) IWICBitmapSource_Release(rgba);
    if (scaler) IWICBitmapScaler_Release(scaler);
    if (frame) IWICBitmapFrameDecode_Release(frame);
    if (decoder) IWICBitmapDecoder_Release(decoder);
    if (stream) IWICStream_Release(stream);
    if (factory) IWICImagingFactory_Release(factory);
    if (SUCCEEDED(init)) CoUninitialize();
    return ok;
}
*/
import "C"

import (
	"bytes"
	"image"
	"unsafe"
)

// JPEG uses the Windows decoder's native reduced-resolution path. Applying
// orientation last means the rotation buffer is only thumbnail-sized.
func JPEG(data []byte, sw, sh, side int) *image.RGBA {
	if len(data) < 2 || len(data) > 20<<20 || side <= 0 || side > 1024 || sw <= 0 || sh <= 0 || sw > 20000 || sh > 20000 || sw*sh > 45_000_000 || max(sw, sh) <= side {
		return nil
	}
	var exif C.int
	if bytes.Contains(data, []byte("Exif\x00\x00")) {
		exif = 1
	}
	w, h := max(1, side*sw/max(sw, sh)), max(1, side*sh/max(sw, sh))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	orientation := int(C.scaleJpeg((*C.BYTE)(unsafe.Pointer(&data[0])), C.UINT(len(data)), C.UINT(sw), C.UINT(sh), (*C.BYTE)(unsafe.Pointer(&dst.Pix[0])), C.UINT(w), C.UINT(h), exif))
	if orientation == 0 {
		return nil
	}
	if orientation == 1 {
		return dst
	}
	ow, oh := w, h
	if orientation >= 5 {
		ow, oh = h, w
	}
	upright := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			tx, ty := x, y
			if orientation >= 5 {
				tx, ty = y, x
			}
			switch orientation {
			case 2, 3, 6, 7:
				tx = ow - 1 - tx
			}
			switch orientation {
			case 3, 4, 7, 8:
				ty = oh - 1 - ty
			}
			upright.SetRGBA(tx, ty, dst.RGBAAt(x, y))
		}
	}
	return upright
}
