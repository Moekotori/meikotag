//go:build windows && cgo

package uiapp

/*
#cgo LDFLAGS: -lole32
#define COBJMACROS
#include <windows.h>
#include <msctf.h>

// Older MinGW headers have the interfaces but omit these SDK constants.
#ifndef TF_IPPMF_FORPROCESS
#define TF_IPPMF_FORPROCESS 0x10000000
#endif
#ifndef TF_IPP_FLAG_ENABLED
#define TF_IPP_FLAG_ENABLED 0x00000002
#endif

// Called once on MyGo's COM-initialized UI thread. Respect other languages
// and any subsequent manual changes. Never enable or install a profile.
static BOOL preferPinyin(void) {
    GUID profiles, iid, keyboard, clsid, guid;
    CLSIDFromString(L"{33C53A50-F456-4884-B049-85FD643ECFED}", &profiles);
    CLSIDFromString(L"{71C6E74C-0F28-11D8-A82A-00065B84435C}", &iid);
    CLSIDFromString(L"{34745C63-B2F0-4784-8B67-5E12C8701A31}", &keyboard);
    CLSIDFromString(L"{81D4E9C9-1D3B-41BC-9E6C-4B40BF79E35E}", &clsid);
    CLSIDFromString(L"{FA550B04-5AD7-411F-A5AC-CA038EC515D7}", &guid);
    ITfInputProcessorProfileMgr *mgr = NULL;
    if (FAILED(CoCreateInstance(&profiles, NULL, CLSCTX_INPROC_SERVER, &iid, (void**)&mgr)))
        return FALSE;

    TF_INPUTPROCESSORPROFILE current = {0}, target = {0};
    BOOL ok = FALSE;
    if (ITfInputProcessorProfileMgr_GetActiveProfile(mgr, &keyboard, &current) == S_OK) {
        if (current.langid != 0x0804 || IsEqualGUID(&current.guidProfile, &guid)) {
            ok = TRUE;
        } else if (ITfInputProcessorProfileMgr_GetProfile(mgr, TF_PROFILETYPE_INPUTPROCESSOR,
                       current.langid, &clsid, &guid, NULL, &target) == S_OK &&
                   (target.dwFlags & TF_IPP_FLAG_ENABLED)) {
            ok = ITfInputProcessorProfileMgr_ActivateProfile(mgr, TF_PROFILETYPE_INPUTPROCESSOR,
                     current.langid, &clsid, &guid, NULL, TF_IPPMF_FORPROCESS) == S_OK;
        }
    }
    ITfInputProcessorProfileMgr_Release(mgr);
    return ok;
}
*/
import "C"

const supportsPinyin = true

func preferPinyin() bool { return C.preferPinyin() != 0 }
