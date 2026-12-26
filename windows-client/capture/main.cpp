#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <windows.h>
#include <d3d11.h>
#include <dxgi1_2.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mferror.h>
#include <mftransform.h>
#include <strmif.h>
#include <codecapi.h>
#include <wmcodecdsp.h>
#include <wrl/client.h>
#include <io.h>
#include <fcntl.h>
#include <algorithm>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include "annex.hpp"

using Microsoft::WRL::ComPtr;
static void check(HRESULT hr) { if (FAILED(hr)) throw hr; }

// Only duplicate the primary display. Never silently map input to a different
// adapter. Rotated outputs and unavailable duplication use desktop BitBlt.
class Desktop {
    ComPtr<ID3D11Device> device;
    ComPtr<ID3D11DeviceContext> context;
    ComPtr<IDXGIOutputDuplication> duplication;
    ComPtr<ID3D11Texture2D> staging;
    ULONGLONG nextAttempt = 0;
    bool fresh = false;
    void connect() {
        check(D3D11CreateDevice(nullptr, D3D_DRIVER_TYPE_HARDWARE, nullptr, 0,
            nullptr, 0, D3D11_SDK_VERSION, &device, nullptr, &context));
        ComPtr<IDXGIDevice> dxgi;
        check(device.As(&dxgi));
        ComPtr<IDXGIAdapter> adapter;
        check(dxgi->GetAdapter(&adapter));
        for (UINT i = 0;; ++i) {
            ComPtr<IDXGIOutput> out;
            check(adapter->EnumOutputs(i, &out));
            DXGI_OUTPUT_DESC info{};
            check(out->GetDesc(&info));
            if (!info.AttachedToDesktop || info.DesktopCoordinates.left ||
                info.DesktopCoordinates.top || info.Rotation != DXGI_MODE_ROTATION_IDENTITY) continue;
            ComPtr<IDXGIOutput1> output;
            check(out.As(&output));
            check(output->DuplicateOutput(device.Get(), &duplication));
            break;
        }
    }
    void acquire() {
        DXGI_OUTDUPL_FRAME_INFO info{};
        ComPtr<IDXGIResource> frame;
        HRESULT hr = duplication->AcquireNextFrame(8, &info, &frame);
        if (hr == DXGI_ERROR_WAIT_TIMEOUT) {
            // A static desktop may have no first DXGI frame. Seed the cache
            // once without discarding a perfectly valid duplication session.
            if (!fresh) { gdi(); fresh = true; }
            return;
        }
        check(hr);
        struct Release { IDXGIOutputDuplication* p; ~Release(){ p->ReleaseFrame(); } } release{duplication.Get()};
        if (info.LastMouseUpdateTime.QuadPart)
            separatePointer = info.PointerPosition.Visible != FALSE;
        ComPtr<ID3D11Texture2D> texture;
        check(frame.As(&texture));
        D3D11_TEXTURE2D_DESC desc{};
        texture->GetDesc(&desc);
        if (desc.Width != UINT(w) || desc.Height != UINT(h) ||
            desc.Format != DXGI_FORMAT_B8G8R8A8_UNORM) throw HRESULT(E_FAIL);
        if (!staging) {
            desc.Usage = D3D11_USAGE_STAGING;
            desc.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
            desc.BindFlags = desc.MiscFlags = 0;
            check(device->CreateTexture2D(&desc, nullptr, &staging));
        }
        context->CopyResource(staging.Get(), texture.Get());
        D3D11_MAPPED_SUBRESOURCE data{};
        check(context->Map(staging.Get(), 0, D3D11_MAP_READ, 0, &data));
        for (int y = 0; y < h; ++y)
            memcpy(pixels.data() + y*w*4, static_cast<BYTE*>(data.pData) + y*data.RowPitch, w*4);
        context->Unmap(staging.Get(), 0);
        fresh = true;
    }
    // Keep the cached desktop clean across timeouts. Only save and restore
    // the clipped cursor rectangle, not a second full-resolution frame.
    bool separatePointer = true;
    Bytes background;
    RECT patch{};
    void restorePointer() {
        if (background.empty()) return;
        int stride = (patch.right-patch.left)*4;
        for (int y=patch.top; y<patch.bottom; ++y)
            memcpy(pixels.data()+4*(y*w+patch.left),background.data()+(y-patch.top)*stride,stride);
        background.clear();
    }
    void drawPointer() {
        CURSORINFO cursor{sizeof(CURSORINFO)};
        if (!separatePointer || !GetCursorInfo(&cursor) || !(cursor.flags & CURSOR_SHOWING)) return;
        ICONINFO icon{};
        if (!GetIconInfo(cursor.hCursor,&icon)) return;
        BITMAP bm{};
        GetObjectW(icon.hbmColor ? icon.hbmColor : icon.hbmMask,sizeof(bm),&bm);
        int cw=bm.bmWidth, ch=icon.hbmColor ? bm.bmHeight : bm.bmHeight/2;
        if (icon.hbmColor) DeleteObject(icon.hbmColor);
        if (icon.hbmMask) DeleteObject(icon.hbmMask);
        int x=cursor.ptScreenPos.x-int(icon.xHotspot), y=cursor.ptScreenPos.y-int(icon.yHotspot);
        RECT bounds{0,0,w,h}, area{x,y,x+cw,y+ch};
        if (!IntersectRect(&patch,&area,&bounds)) return;
        int width=patch.right-patch.left, height=patch.bottom-patch.top;
        background.resize(size_t(width)*height*4);
        for (int j=0; j<height; ++j)
            memcpy(background.data()+4*j*width,pixels.data()+4*((patch.top+j)*w+patch.left),4*width);
        BITMAPINFO bi{};
        bi.bmiHeader={sizeof(BITMAPINFOHEADER),width,-height,1,32,BI_RGB};
        HDC dc=CreateCompatibleDC(nullptr);
        if (!dc) return;
        void* bits=nullptr;
        HBITMAP image=CreateDIBSection(dc,&bi,DIB_RGB_COLORS,&bits,nullptr,0);
        auto old=image ? SelectObject(dc,image) : nullptr;
        if (old) {
            memcpy(bits,background.data(),background.size());
            if (DrawIconEx(dc,x-patch.left,y-patch.top,cursor.hCursor,cw,ch,0,nullptr,DI_NORMAL)) {
                GdiFlush();
                for (int j=0; j<height; ++j)
                    memcpy(pixels.data()+4*((patch.top+j)*w+patch.left),static_cast<BYTE*>(bits)+4*j*width,4*width);
            }
            SelectObject(dc,old);
        }
        if (image) DeleteObject(image);
        DeleteDC(dc);
    }
    void gdi() {
        separatePointer = true;
        HDC screen = GetDC(nullptr);
        if (!screen) throw HRESULT(E_ACCESSDENIED);
        HDC dc = CreateCompatibleDC(screen);
        BITMAPINFO bi{};
        bi.bmiHeader = {sizeof(BITMAPINFOHEADER), w, -h, 1, 32, BI_RGB};
        void* ptr = nullptr;
        HBITMAP bitmap = CreateDIBSection(screen, &bi, DIB_RGB_COLORS, &ptr, nullptr, 0);
        auto old = SelectObject(dc, bitmap);
        bool ok = old && BitBlt(dc, 0, 0, w, h, screen, 0, 0, SRCCOPY | CAPTUREBLT);
        if (ok) { GdiFlush(); memcpy(pixels.data(), ptr, pixels.size()); }
        SelectObject(dc, old);
        DeleteObject(bitmap);
        DeleteDC(dc);
        ReleaseDC(nullptr, screen);
        if (!ok) throw HRESULT(E_FAIL);
    }
public:
    int w = GetSystemMetrics(SM_CXSCREEN), h = GetSystemMetrics(SM_CYSCREEN);
    Bytes pixels;
    Desktop(bool synthetic = false) {
        if (synthetic) { w = 320; h = 240; }
        if (w < 2 || h < 2 || w > 16384 || h > 16384) throw HRESULT(E_FAIL);
        pixels.resize(size_t(w)*h*4);
    }
    void read() {
        // The daemon retries on EOF, renegotiating size and parameter sets.
        if (w != GetSystemMetrics(SM_CXSCREEN) || h != GetSystemMetrics(SM_CYSCREEN))
            throw HRESULT(DXGI_ERROR_ACCESS_LOST);
        restorePointer();
        if (GetTickCount64() >= nextAttempt) {
            try {
                if (!duplication) connect();
                acquire();
                drawPointer();
                return;
            } catch (HRESULT) {
                fresh = false;
                staging.Reset(); duplication.Reset(); context.Reset(); device.Reset();
                nextAttempt = GetTickCount64() + 2000;
            }
        }
        gdi();
        drawPointer();
    }
    // Limited-range BT.601, interleaved chroma averaged over each 2x2 block.
    void nv12(BYTE* dst, int width, int height) const {
        BYTE* uv = dst + width*height;
        for (int y=0; y<height; y+=2) for (int x=0; x<width; x+=2) {
            int r=0, g=0, b=0;
            for (int j=0; j<2; ++j) for (int i=0; i<2; ++i) {
                auto p = pixels.data() + 4*(((y+j)*h/height)*w + (x+i)*w/width);
                dst[(y+j)*width+x+i] = BYTE(16 + ((66*p[2]+129*p[1]+25*p[0]+128)>>8));
                r+=p[2]; g+=p[1]; b+=p[0];
            }
            *uv++ = BYTE(128 + ((-38*r-74*g+112*b+512)>>10));
            *uv++ = BYTE(128 + ((112*r-94*g-18*b+512)>>10));
        }
    }
};

static ComPtr<IMFSample> sample(DWORD size) {
    ComPtr<IMFSample> s;
    ComPtr<IMFMediaBuffer> buffer;
    check(MFCreateSample(&s));
    check(MFCreateMemoryBuffer(size, &buffer));
    check(s->AddBuffer(buffer.Get()));
    return s;
}

class Encoder {
    ComPtr<IMFTransform> mft;
    ComPtr<ICodecAPI> control;
    ParameterSets sets;
    int w,h,fps;
    bool receivedIDR = false;
    LONGLONG frame = 0;
    MFT_OUTPUT_STREAM_INFO info{};
    void media(bool output, int rate) {
        ComPtr<IMFMediaType> type;
        check(MFCreateMediaType(&type));
        check(type->SetGUID(MF_MT_MAJOR_TYPE, MFMediaType_Video));
        check(type->SetGUID(MF_MT_SUBTYPE, output ? MFVideoFormat_H264 : MFVideoFormat_NV12));
        check(MFSetAttributeSize(type.Get(), MF_MT_FRAME_SIZE, w,h));
        check(MFSetAttributeRatio(type.Get(), MF_MT_FRAME_RATE, fps,1));
        check(MFSetAttributeRatio(type.Get(), MF_MT_PIXEL_ASPECT_RATIO, 1,1));
        check(type->SetUINT32(MF_MT_INTERLACE_MODE, MFVideoInterlace_Progressive));
        if (output) {
            check(type->SetUINT32(MF_MT_AVG_BITRATE, rate*1000));
            check(type->SetUINT32(MF_MT_MPEG2_PROFILE, 66)); // baseline
            check(mft->SetOutputType(0, type.Get(), 0));
        } else check(mft->SetInputType(0, type.Get(), 0));
    }
    void refreshOutput() {
        check(mft->GetOutputStreamInfo(0,&info));
        sets = {};
        ComPtr<IMFMediaType> current;
        check(mft->GetOutputCurrentType(0,&current));
        UINT32 size = 0;
        if (SUCCEEDED(current->GetBlobSize(MF_MT_MPEG_SEQUENCE_HEADER,&size)) && size) {
            Bytes header(size);
            check(current->GetBlob(MF_MT_MPEG_SEQUENCE_HEADER,header.data(),size,nullptr));
            sets.prepare(header);
        }
    }
    void renegotiate() {
        for (DWORD i=0;; ++i) {
            ComPtr<IMFMediaType> type;
            check(mft->GetOutputAvailableType(0,i,&type));
            GUID subtype{};
            if (FAILED(type->GetGUID(MF_MT_SUBTYPE,&subtype)) || subtype != MFVideoFormat_H264) continue;
            if (SUCCEEDED(mft->SetOutputType(0,type.Get(),0))) {
                refreshOutput();
                return;
            }
        }
    }
    void output() {
        unsigned changes = 0;
        for (;;) {
            ComPtr<IMFSample> out;
            if (!(info.dwFlags & MFT_OUTPUT_STREAM_PROVIDES_SAMPLES))
                out = sample(std::max<DWORD>(info.cbSize, w*h*2));
            MFT_OUTPUT_DATA_BUFFER data{};
            data.pSample = out.Get();
            DWORD status = 0;
            HRESULT hr = mft->ProcessOutput(0, 1, &data, &status);
            if (data.pEvents) data.pEvents->Release();
            if (!out && data.pSample) out.Attach(data.pSample);
            if (hr == MF_E_TRANSFORM_NEED_MORE_INPUT) return;
            if (hr == MF_E_TRANSFORM_STREAM_CHANGE && ++changes <= 8) {
                renegotiate();
                continue;
            }
            check(hr);
            if (!out) throw HRESULT(E_FAIL);
            ComPtr<IMFMediaBuffer> buffer;
            check(out->ConvertToContiguousBuffer(&buffer));
            BYTE* p = nullptr;
            DWORD n = 0;
            check(buffer->Lock(&p, nullptr, &n));
            Bytes raw(p,p+n);
            buffer->Unlock();
            if (!n) continue;
            Bytes au = annex(raw.data(), raw.size());
            bool key = sets.prepare(au);
            receivedIDR |= key;
            n = DWORD(au.size());
            if (n > 8*1024*1024) throw HRESULT(E_FAIL);
            BYTE hdr[] = {BYTE(n>>24), BYTE(n>>16), BYTE(n>>8), BYTE(n), BYTE(key)};
            if (fwrite(hdr,1,5,stdout)!=5 || fwrite(au.data(),1,n,stdout)!=n || fflush(stdout))
                throw HRESULT(E_ABORT);
        }
    }
public:
    Encoder(int width,int height,int frequency,int rate):w(width),h(height),fps(frequency) {
        check(CoCreateInstance(CLSID_CMSH264EncoderMFT,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(&mft)));
        check(mft->QueryInterface(IID_ICodecAPI, reinterpret_cast<void**>(control.GetAddressOf())));
        VARIANT low{}; low.vt = VT_BOOL; low.boolVal = VARIANT_TRUE;
        control->SetValue(&CODECAPI_AVLowLatencyMode, &low);
        media(true,rate);
        media(false,rate);

        check(mft->ProcessMessage(MFT_MESSAGE_NOTIFY_BEGIN_STREAMING,0));
        check(mft->ProcessMessage(MFT_MESSAGE_NOTIFY_START_OF_STREAM,0));
        refreshOutput();
    }
    bool ready() const { return receivedIDR; }
    void encode(const Desktop& desktop,bool force) {
        if (force || frame%(fps*2)==0) {
            VARIANT v{}; v.vt=VT_UI4; v.ulVal=1;
            control->SetValue(&CODECAPI_AVEncVideoForceKeyFrame,&v);
        }
        DWORD len = w*h*3/2;
        auto in = sample(len);
        ComPtr<IMFMediaBuffer> buffer;
        check(in->GetBufferByIndex(0,&buffer));
        BYTE* p = nullptr;
        check(buffer->Lock(&p,nullptr,nullptr));
        desktop.nv12(p,w,h);
        check(buffer->Unlock());
        check(buffer->SetCurrentLength(len));
        check(in->SetSampleTime(frame++*10000000/fps));
        check(in->SetSampleDuration(10000000/fps));
        // NOTACCEPTING leaves ownership with us. Drain and resubmit the
        // identical sample (including timestamp), bounding broken MFT loops.
        for (unsigned retries=0;; ++retries) {
            HRESULT hr = mft->ProcessInput(0,in.Get(),0);
            if (hr != MF_E_NOTACCEPTING || retries == 8) { check(hr); break; }
            output();
        }
        output();
    }
};

static void stream(int argc,char** argv) {
    int fps=24, bitrate=900, width=1280;
    if (argc==2 && !strcmp(argv[1],"--self-test")) {
        Desktop source(true);
        Encoder encoder(source.w,source.h,24,900);
        for (int i=0; i<48 && !encoder.ready(); ++i) encoder.encode(source,i==0);
        if (!encoder.ready()) throw HRESULT(E_FAIL);
        return;
    }
    bool snapshot=false;
    for (int i=1;i<argc;++i) {
        if (!strcmp(argv[i],"--snapshot")) snapshot=true;
        else if (!strcmp(argv[i],"--mic-probe") || !strcmp(argv[i],"--mic-sink")) throw HRESULT(E_NOTIMPL);
        else if (i+1<argc) {
            const char* arg=argv[i++];
            if (!strcmp(arg,"-f")) fps=std::clamp(atoi(argv[i]),1,60);
            if (!strcmp(arg,"-b")) bitrate=std::clamp(atoi(argv[i]),100,45000);
            if (!strcmp(arg,"-w")) width=std::clamp(atoi(argv[i]),160,3840);
        }
    }
    Desktop desktop;
    if (snapshot) {
        desktop.read();
        int dims[]={desktop.w,desktop.h};
        fwrite(dims,sizeof(int),2,stdout);
        fwrite(desktop.pixels.data(),1,desktop.pixels.size(),stdout);
        return;
    }
    width = std::min({width,desktop.w,2160*desktop.w/desktop.h}) & ~1;
    int height = (width*desktop.h/desktop.w)&~1;
    HANDLE input=GetStdHandle(STD_INPUT_HANDLE);
    char line[128]{};
    size_t used=0;
    bool announced=false;
    for (;;) {
        Encoder encoder(width,height,fps,bitrate);
        if (!announced) {
            fprintf(stderr,"VD_READY 0 %d %d 1\n",width,height);
            fflush(stderr);
            announced=true;
        }
        const int initial=bitrate;
        while (initial==bitrate) {
            auto start=GetTickCount64();
            bool force=false;
            DWORD available=0;
            if (!PeekNamedPipe(input,nullptr,0,nullptr,&available,nullptr)) return;
            while (available--) {
                char c;
                DWORD read=0;
                if (!ReadFile(input,&c,1,&read,nullptr) || !read) return;
                if (c!='\n') { if (used+1<sizeof(line)) line[used++]=c; continue; }
                line[used]=0; used=0;
                if (line[0]=='K') force=true;
                if (line[0]=='B' && line[1]==' ') bitrate=std::clamp(atoi(line+2),100,45000);
            }
            if (initial!=bitrate) break; // new MFT starts with an IDR
            desktop.read();
            encoder.encode(desktop,force);
            auto elapsed=GetTickCount64()-start;
            if (elapsed<1000u/fps) Sleep(DWORD(1000u/fps-elapsed));
        }
    }
}
int main(int argc,char** argv) {
    using SetDpi = BOOL (WINAPI*)(HANDLE);
    auto setDpi = reinterpret_cast<SetDpi>(GetProcAddress(GetModuleHandleW(L"user32.dll"),
                                                        "SetProcessDpiAwarenessContext"));
    // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is the pseudo-handle -4.
    if (!setDpi || !setDpi(reinterpret_cast<HANDLE>(INT_PTR(-4)))) SetProcessDPIAware();
    _setmode(_fileno(stdout),_O_BINARY);
    try {
        check(CoInitializeEx(nullptr,COINIT_MULTITHREADED));
        check(MFStartup(MF_VERSION));
        stream(argc,argv);
        MFShutdown();
        CoUninitialize();
        return 0;
    } catch (HRESULT hr) { fprintf(stderr,"capture HRESULT %08lx\n",hr); }
      catch (const std::exception& e) { fprintf(stderr,"capture: %s\n",e.what()); }
    return 1;
}
