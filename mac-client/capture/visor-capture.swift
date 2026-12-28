import Foundation
import AppKit
import ApplicationServices
import CoreGraphics
import ScreenCaptureKit
import VideoToolbox
import CoreMedia
import CoreVideo
import CryptoKit
import CoreAudio
import AudioToolbox
import AVFoundation
import ObjectiveC

// stdout records: BE32 payload length, flags (key=1, HEVC=2, stereo IMA=128, stereo Opus=129), payload.
struct CaptureConfig {
    var hevc = false
    var audio = false
    var opus = false
    var virtual: String?
    var displayIndex: Int = 1 // 1-based matching macOS display order
    var fps: Int = 60
    var bitrateKbps: Int = 5000
    var maxWidth: Int = 1920
}

func parseArgs() -> CaptureConfig {
    var cfg = CaptureConfig()
    let args = CommandLine.arguments
    var i = 1
    while i < args.count {
        switch args[i] {
        case "--codec" where i + 1 < args.count:
            i += 1
            cfg.hevc = args[i] == "hevc"
        case "--audio": cfg.audio = true
        case "--opus": cfg.opus = true
        case "--virtual-display" where i + 1 < args.count:
            i += 1
            cfg.virtual = args[i]
        case "-d", "--display":
            if i + 1 < args.count, let v = Int(args[i + 1]) { cfg.displayIndex = max(1, v); i += 1 }
        case "-f", "--fps":
            if i + 1 < args.count, let v = Int(args[i + 1]) { cfg.fps = max(1, min(120, v)); i += 1 }
        case "-b", "--bitrate":
            if i + 1 < args.count, let v = Int(args[i + 1]) { cfg.bitrateKbps = max(300, min(32000, v)); i += 1 }
        case "-w", "--width":
            if i + 1 < args.count, let v = Int(args[i + 1]) { cfg.maxWidth = max(640, min(3840, v)); i += 1 }
        default:
            break
        }
        i += 1
    }
    return cfg
}

private final class SendablePixelBuffer: @unchecked Sendable {
    let buffer: CVPixelBuffer
    init(_ buffer: CVPixelBuffer) { self.buffer = buffer }
}

// Arm on real input or a burst of complete SCStream frames. An isolated
// cursor blink, PLI replay or trailing flush cannot sustain an idle IDR loop.
struct IdleSharpness {
    private var last: UInt64?
    private var armed = false
    private var sent: UInt64?
    private var lastRepair: UInt64?

    mutating func repaired(at ms: UInt64) { lastRepair = ms }

    mutating func activity(at ms: UInt64, input: Bool) -> Bool {
        armed = armed || input || (last.map { ms - $0 < 250 } ?? false)
        last = ms
        return armed
    }

    mutating func consume(at ms: UInt64) -> Bool {
        guard armed, let last, ms - last >= 250 else { return false }
        armed = false
        if let lastRepair, ms - lastRepair < 25 { return false }
        if let sent, ms - sent < 1000 { return false }
        sent = ms
        return true
    }
}

final class VideoEncoder {
    private let hevc: Bool
    private var session: VTCompressionSession?
    private let stdoutFD: Int32 = FileHandle.standardOutput.fileDescriptor
    private let writeLock = NSLock()
    private let encodeQueue = DispatchQueue(label: "com.visor.h264.encode", qos: .userInteractive)
    private var lastPTSUs: Int64 = 0
    private var lastEncodeTime: CFAbsoluteTime = 0
    private var lastPixelBuffer: CVPixelBuffer?
    private var sharpness = IdleSharpness()
    private var sharpWork: DispatchWorkItem?
    private let normalQuality: Double
    private var settleWorkItem: DispatchWorkItem?
    private var settleSentForLastFrame = false
    private var forceKeyFrameNext = true
    private var cachedRawSPS: [UInt8] = []
    private var cachedPatchedSPS: [UInt8] = []
    private let fps: Int
    private let settleDelayMs: Int
    private let settleMinGapSec: Double

    init(width: Int32, height: Int32, fps: Int, bitrateKbps: Int, hevc: Bool) throws {
        self.hevc = hevc
        self.normalQuality = hevc && bitrateKbps <= 4500 ? 0.94 : 0.92
        self.fps = fps
        // Must exceed one real VSync-aligned frame interval (e.g. 24fps on 60Hz emits every 50ms)
        // so trailing flush P-frames only fire when screen motion truly stops instead of doubling FPS.
        let frameIntervalMs = max(16, Int((1000.0 / Double(max(1, fps))).rounded(.up)))
        self.settleDelayMs = max(55, frameIntervalMs + 35)
        self.settleMinGapSec = Double(self.settleDelayMs - 5) / 1000.0
        var s: VTCompressionSession?
        let encoderSpec: [CFString: Any] = [
            kVTVideoEncoderSpecification_EnableHardwareAcceleratedVideoEncoder: true
        ]
        let status = VTCompressionSessionCreate(
            allocator: kCFAllocatorDefault,
            width: width,
            height: height,
            codecType: hevc ? kCMVideoCodecType_HEVC : kCMVideoCodecType_H264,
            encoderSpecification: encoderSpec as CFDictionary,
            imageBufferAttributes: nil,
            compressedDataAllocator: nil,
            outputCallback: { refcon, _, status, _, sampleBuffer in
                guard status == noErr, let refcon = refcon, let sb = sampleBuffer else { return }
                let enc = Unmanaged<VideoEncoder>.fromOpaque(refcon).takeUnretainedValue()
                enc.handleEncodedSample(sb)
            },
            refcon: Unmanaged.passUnretained(self).toOpaque(),
            compressionSessionOut: &s
        )
        guard status == noErr, let sess = s else {
            throw NSError(domain: "VideoEncoder", code: Int(status), userInfo: [NSLocalizedDescriptionKey: "VTCompressionSessionCreate failed: \(status)"])
        }
        self.session = sess

        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_AllowFrameReordering, value: kCFBooleanFalse)
        // Minimize encoder lookahead buffering so remote dragging & clicks reflect with minimal glass-to-glass lag
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_MaxFrameDelayCount, value: NSNumber(value: 0))
        // For high-bitrate LAN (60fps), prioritize speed; for cloud 4K HEVC (<=4.5Mbps),
        // let Apple Silicon's hardware encoder maximize text/UI sharpness at low bitrates.
        let lowBitrateSharp = hevc && bitrateKbps <= 4500
        VTSessionSetProperty(sess, key: "PrioritizeEncodingSpeedOverQuality" as CFString, value: lowBitrateSharp ? kCFBooleanFalse : kCFBooleanTrue)
        if hevc {
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_ProfileLevel, value: kVTProfileLevel_HEVC_Main_AutoLevel)
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_AllowOpenGOP, value: kCFBooleanFalse)
        } else {
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_ProfileLevel, value: kVTProfileLevel_H264_High_AutoLevel)
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_H264EntropyMode, value: kVTH264EntropyMode_CABAC)
        }
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_Quality, value: NSNumber(value: normalQuality))
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_ColorPrimaries, value: kCVImageBufferColorPrimaries_ITU_R_709_2)
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_TransferFunction, value: kCVImageBufferTransferFunction_ITU_R_709_2)
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_YCbCrMatrix, value: kCVImageBufferYCbCrMatrix_ITU_R_709_2)
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: NSNumber(value: fps))
        // Long 10s GOP eliminates periodic 2-second 4K IDR Wi-Fi microburst stutter; on-demand PLI ("K\n") recovers any loss in <25ms.
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_MaxKeyFrameInterval, value: NSNumber(value: max(fps * 10, 300)))
        VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_MaxKeyFrameIntervalDuration, value: NSNumber(value: 10.0))

        Self.applyBitrate(bitrateKbps, to: sess)
        VTCompressionSessionPrepareToEncodeFrames(sess)
    }

    func updateBitrate(_ kbps: Int) {
        encodeQueue.async { [weak self] in
            guard let sess = self?.session else { return }
            Self.applyBitrate(min(32000, max(800, kbps)), to: sess)
        }
    }

    private static func applyBitrate(_ bitrateKbps: Int, to sess: VTCompressionSession) {
        let bps = bitrateKbps * 1000
        let average = VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_AverageBitRate, value: NSNumber(value: bps))
        // Tighten the peak on constrained links without resetting the encoder.
        let peakRatio = bitrateKbps <= 4500 ? 1.15 : 1.35
        let dataRateLimits: [NSNumber] = [NSNumber(value: Int(Double(bps) * peakRatio / 8.0)), NSNumber(value: 1)]
        let limits = VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_DataRateLimits, value: dataRateLimits as CFArray)
        if average != noErr || limits != noErr {
            fputs("[visor-capture] bitrate properties failed average=\(average) limits=\(limits)\n", stderr)
        }
    }

    private func nextMonotonicPTS() -> CMTime {
        var nowUs = Int64(CFAbsoluteTimeGetCurrent() * 1_000_000.0)
        if nowUs <= lastPTSUs {
            nowUs = lastPTSUs + 1_000
        }
        lastPTSUs = nowUs
        return CMTime(value: nowUs, timescale: 1_000_000)
    }

    private func encodeLocked(_ pixelBuffer: CVPixelBuffer, forceKey: Bool) {
        guard let sess = session else { return }
        let frameProps: CFDictionary? = forceKey
            ? ([kVTEncodeFrameOptionKey_ForceKeyFrame: kCFBooleanTrue] as CFDictionary)
            : nil
        let ts = nextMonotonicPTS()
        lastEncodeTime = CFAbsoluteTimeGetCurrent()
        VTCompressionSessionEncodeFrame(sess, imageBuffer: pixelBuffer, presentationTimeStamp: ts, duration: .invalid, frameProperties: frameProps, sourceFrameRefcon: nil, infoFlagsOut: nil)
    }

    private func finishCachedKeyFrame() {
        settleWorkItem?.cancel()
        settleWorkItem = nil
        forceKeyFrameNext = false
        settleSentForLastFrame = true
    }

    func requestKeyFrame() {
        encodeQueue.async { [weak self] in
            guard let self = self else { return }
            self.forceKeyFrameNext = true
            // When Mac screen is static after an action, SCStream emits no new frames;
            // immediately re-encode the cached pixelBuffer as an IDR so PLI / Cloud recovery takes <30ms!
            guard self.lastPixelBuffer != nil else { return }
            let delay = max(0, 0.025 - (CFAbsoluteTimeGetCurrent() - self.lastEncodeTime))
            self.encodeQueue.asyncAfter(deadline: .now() + delay) { [weak self] in
                guard let self, self.forceKeyFrameNext, let pb = self.lastPixelBuffer else { return }
                self.finishCachedKeyFrame()
                self.sharpness.repaired(at: DispatchTime.now().uptimeNanoseconds / 1_000_000)
                self.encodeLocked(pb, forceKey: true)
            }
        }
    }

    func inputActivity() {
        encodeQueue.async { [weak self] in self?.scheduleSharpness(input: true) }
    }

    private func scheduleSharpness(input: Bool) {
        guard sharpness.activity(at: DispatchTime.now().uptimeNanoseconds / 1_000_000, input: input) else { return }
        sharpWork?.cancel()
        let work = DispatchWorkItem { [weak self] in
            guard let self, let sess = self.session, let pb = self.lastPixelBuffer,
                  self.sharpness.consume(at: DispatchTime.now().uptimeNanoseconds / 1_000_000) else { return }
            self.finishCachedKeyFrame()
            // Keep the negotiated rate limits, even while recovering from congestion.
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_Quality, value: NSNumber(value: 1.0))
            self.encodeLocked(pb, forceKey: true)
            VTSessionSetProperty(sess, key: kVTCompressionPropertyKey_Quality, value: NSNumber(value: self.normalQuality))
        }
        sharpWork = work
        encodeQueue.asyncAfter(deadline: .now() + .milliseconds(250), execute: work)
    }

    func encode(pixelBuffer: CVPixelBuffer, pts: CMTime) {
        _ = pts
        let boxed = SendablePixelBuffer(pixelBuffer)
        encodeQueue.async { [weak self] in
            guard let self = self else { return }
            self.settleWorkItem?.cancel()
            self.settleWorkItem = nil

            let pb = boxed.buffer
            self.lastPixelBuffer = pb
            self.scheduleSharpness(input: false)
            self.settleSentForLastFrame = false
            let needKey = self.forceKeyFrameNext
            self.forceKeyFrameNext = false
            self.encodeLocked(pb, forceKey: needKey)

            // Schedule a single lightweight trailing flush P-frame once motion genuinely stops:
            // delay scales above one frame interval so active streams never double-encode frames,
            // while post-click static screens still flush hardware decoder pipelines cleanly.
            let delayMs = self.settleDelayMs
            let minGapSec = self.settleMinGapSec
            let work = DispatchWorkItem { [weak self] in
                guard let self = self, !self.settleSentForLastFrame, let pb = self.lastPixelBuffer else { return }
                if (CFAbsoluteTimeGetCurrent() - self.lastEncodeTime) >= minGapSec {
                    self.settleSentForLastFrame = true
                    let fk = self.forceKeyFrameNext
                    self.forceKeyFrameNext = false
                    self.encodeLocked(pb, forceKey: fk)
                }
            }
            self.settleWorkItem = work
            self.encodeQueue.asyncAfter(deadline: .now() + .milliseconds(delayMs), execute: work)
        }
    }

    private func patchSPSIfNeeded(_ rawSPS: [UInt8]) -> [UInt8] {
        writeLock.lock()
        if rawSPS == cachedRawSPS && !cachedPatchedSPS.isEmpty {
            let out = cachedPatchedSPS
            writeLock.unlock()
            return out
        }
        writeLock.unlock()

        let patched = injectZeroReorderVUI(spsNALU: rawSPS)
        writeLock.lock()
        cachedRawSPS = rawSPS
        cachedPatchedSPS = patched
        writeLock.unlock()
        return patched
    }

    private func handleEncodedSample(_ sampleBuffer: CMSampleBuffer) {
        guard CMSampleBufferDataIsReady(sampleBuffer) else { return }
        var isKeyFrame = true
        if let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[CFString: Any]],
           let first = attachments.first,
           let notSync = first[kCMSampleAttachmentKey_NotSync] as? Bool {
            isKeyFrame = !notSync
        }

        let startCode: [UInt8] = [0x00, 0x00, 0x00, 0x01]
        var annexB = Data()

        if isKeyFrame && hevc {
            guard let fmt = sampleBuffer.formatDescription else { return }
            for index in 0..<3 {
                var ptr: UnsafePointer<UInt8>?
                var size = 0
                guard CMVideoFormatDescriptionGetHEVCParameterSetAtIndex(fmt, parameterSetIndex: index,
                    parameterSetPointerOut: &ptr, parameterSetSizeOut: &size, parameterSetCountOut: nil,
                    nalUnitHeaderLengthOut: nil) == noErr, let ptr, size > 0,
                    Int((ptr[0] >> 1) & 63) == 32 + index else { return }
                annexB.append(contentsOf: startCode)
                annexB.append(ptr, count: size)
            }
        } else if isKeyFrame, let fmtDesc = CMSampleBufferGetFormatDescription(sampleBuffer) {
            var spsPtr: UnsafePointer<UInt8>?
            var spsLen: Int = 0
            var ppsPtr: UnsafePointer<UInt8>?
            var ppsLen: Int = 0
            if CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmtDesc, parameterSetIndex: 0, parameterSetPointerOut: &spsPtr, parameterSetSizeOut: &spsLen, parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil) == noErr,
               let sps = spsPtr, spsLen > 0 {
                let rawSPS = Array(UnsafeBufferPointer(start: sps, count: spsLen))
                let outSPS = patchSPSIfNeeded(rawSPS)
                annexB.append(contentsOf: startCode)
                annexB.append(contentsOf: outSPS)
            }
            if CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmtDesc, parameterSetIndex: 1, parameterSetPointerOut: &ppsPtr, parameterSetSizeOut: &ppsLen, parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil) == noErr,
               let pps = ppsPtr, ppsLen > 0 {
                annexB.append(contentsOf: startCode)
                annexB.append(pps, count: ppsLen)
            }
        }

        guard var blockBuf = CMSampleBufferGetDataBuffer(sampleBuffer) else { return }
        let length = CMBlockBufferGetDataLength(blockBuf)
        if !CMBlockBufferIsRangeContiguous(blockBuf, atOffset: 0, length: length) {
            var contiguous: CMBlockBuffer?
            guard CMBlockBufferCreateContiguous(allocator: nil, sourceBuffer: blockBuf, blockAllocator: nil,
                customBlockSource: nil, offsetToData: 0, dataLength: length, flags: 0,
                blockBufferOut: &contiguous) == noErr, let contiguous else { return }
            blockBuf = contiguous
        }
        defer { withExtendedLifetime(blockBuf) {} }
        var totalLen: Int = 0
        var dataPtr: UnsafeMutablePointer<Int8>?
        guard CMBlockBufferGetDataPointer(blockBuf, atOffset: 0, lengthAtOffsetOut: nil, totalLengthOut: &totalLen, dataPointerOut: &dataPtr) == kCMBlockBufferNoErr,
              let basePtr = dataPtr else { return }

        var offset = 0
        var hasIDR = false
        while offset + 4 <= totalLen {
            var naluLenBE: UInt32 = 0
            memcpy(&naluLenBE, basePtr.advanced(by: offset), 4)
            let naluLen = Int(UInt32(bigEndian: naluLenBE))
            offset += 4
            guard naluLen > 0, offset + naluLen <= totalLen else { return }
            if hevc {
                let type = (UInt8(bitPattern: basePtr[offset]) >> 1) & 63
                if type == 19 || type == 20 { hasIDR = true }
            }
            annexB.append(contentsOf: startCode)
            annexB.append(UnsafeRawPointer(basePtr.advanced(by: offset)).assumingMemoryBound(to: UInt8.self), count: naluLen)
            offset += naluLen
        }

        guard !annexB.isEmpty, offset == totalLen, totalLen > 0 else { return }
        if hevc && isKeyFrame && !hasIDR { return }

        writeFrame(annexB, flags: (hevc ? 2 : 0) | (isKeyFrame ? 1 : 0))
    }

    func writeFrame(_ annexB: Data, flags: UInt8) {
        var packet = Data(capacity: 5 + annexB.count)
        var lenBE = UInt32(annexB.count).bigEndian
        withUnsafeBytes(of: &lenBE) { packet.append(contentsOf: $0) }
        packet.append(flags)
        packet.append(annexB)

        writeLock.lock()
        defer { writeLock.unlock() }
        packet.withUnsafeBytes { rawBuf in
            guard let base = rawBuf.baseAddress else { return }
            var written = 0
            while written < packet.count {
                let n = Darwin.write(stdoutFD, base.advanced(by: written), packet.count - written)
                if n < 0 {
                    if errno == EINTR {
                        continue
                    }
                    fputs("[visor-capture] stdout write failed errno=\(errno)\n", stderr)
                    Darwin.exit(0)
                }
                if n == 0 {
                    fputs("[visor-capture] stdout closed\n", stderr)
                    Darwin.exit(0)
                }
                written += n
            }
        }
    }

    func invalidate() {
        encodeQueue.sync {
            sharpWork?.cancel()
            sharpWork = nil
            settleWorkItem?.cancel()
            settleWorkItem = nil
            lastPixelBuffer = nil
            if let sess = session {
                VTCompressionSessionCompleteFrames(sess, untilPresentationTimeStamp: .invalid)
                VTCompressionSessionInvalidate(sess)
                session = nil
            }
        }
    }
}

// MARK: - H.264 SPS Zero-Reorder VUI Patcher
// VideoToolbox High-Profile omits VUI (vui_parameters_present_flag=0) with poc_type=0,
// which per ITU-T H.264 Annex E causes Android MediaCodec decoders to default max_num_reorder_frames
// to MaxDpbFrames (4..16 frames) and stall static post-click frames in the DPB reorder buffer.
// Appending minimal VUI bitstream_restriction (max_num_reorder_frames=0) forces immediate 0-frame output.

private struct H264BitReader {
    let bytes: [UInt8]
    var bitPos: Int = 0
    var overflow: Bool = false

    var totalBits: Int { bytes.count * 8 }

    mutating func readBit() -> UInt32 {
        if bitPos >= totalBits {
            overflow = true
            return 0
        }
        let b = (bytes[bitPos >> 3] >> (7 - (bitPos & 7))) & 1
        bitPos += 1
        return UInt32(b)
    }

    mutating func readBits(_ count: Int) -> UInt32 {
        var v: UInt32 = 0
        for _ in 0..<count {
            v = (v << 1) | readBit()
        }
        return v
    }

    mutating func readUE() -> UInt32 {
        var zeros = 0
        while !overflow && readBit() == 0 {
            zeros += 1
            if zeros > 31 {
                overflow = true
                return 0
            }
        }
        if zeros == 0 { return 0 }
        let suffix = readBits(zeros)
        return ((1 << zeros) - 1) + suffix
    }

    mutating func readSE() -> Int32 {
        let code = readUE()
        if (code & 1) == 1 {
            return Int32((code + 1) >> 1)
        }
        return -Int32(code >> 1)
    }

    mutating func skipScalingList(size: Int) {
        var lastScale: Int32 = 8
        var nextScale: Int32 = 8
        for _ in 0..<size {
            if nextScale != 0 {
                let delta = readSE()
                nextScale = (lastScale + delta + 256) % 256
            }
            lastScale = (nextScale == 0) ? lastScale : nextScale
        }
    }
}

private struct H264BitWriter {
    var bytes: [UInt8] = []
    private var curByte: UInt8 = 0
    private var bitCount: Int = 0

    mutating func writeBit(_ bit: UInt32) {
        curByte = (curByte << 1) | UInt8(bit & 1)
        bitCount += 1
        if bitCount == 8 {
            bytes.append(curByte)
            curByte = 0
            bitCount = 0
        }
    }

    mutating func writeUE(_ val: UInt32) {
        let code = val + 1
        var bits = 0
        var tmp = code
        while tmp > 1 {
            tmp >>= 1
            bits += 1
        }
        for _ in 0..<bits {
            writeBit(0)
        }
        for i in stride(from: bits, through: 0, by: -1) {
            writeBit((code >> i) & 1)
        }
    }

    mutating func finishRBSP() {
        writeBit(1) // rbsp_stop_one_bit
        while bitCount != 0 {
            writeBit(0)
        }
    }
}

private func removeEmulationPrevention(_ data: ArraySlice<UInt8>) -> [UInt8] {
    var out: [UInt8] = []
    out.reserveCapacity(data.count)
    var zeros = 0
    for b in data {
        if zeros == 2 && b == 0x03 {
            zeros = 0
            continue
        }
        out.append(b)
        zeros = (b == 0x00) ? (zeros + 1) : 0
    }
    return out
}

private func addEmulationPrevention(_ rbsp: [UInt8]) -> [UInt8] {
    var out: [UInt8] = []
    out.reserveCapacity(rbsp.count + 4)
    var zeros = 0
    for b in rbsp {
        if zeros == 2 && b <= 0x03 {
            out.append(0x03)
            zeros = 0
        }
        out.append(b)
        zeros = (b == 0x00) ? (zeros + 1) : 0
    }
    return out
}

private func injectZeroReorderVUI(spsNALU: [UInt8]) -> [UInt8] {
    guard spsNALU.count >= 5, (spsNALU[0] & 0x1F) == 7 else { return spsNALU }
    let rbsp = removeEmulationPrevention(spsNALU[1...])
    var r = H264BitReader(bytes: rbsp)

    let profileIDC = r.readBits(8)
    _ = r.readBits(8) // constraint_set_flags
    _ = r.readBits(8) // level_idc
    _ = r.readUE()    // seq_parameter_set_id

    let highProfiles: Set<UInt32> = [100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135]
    if highProfiles.contains(profileIDC) {
        let chromaFormatIDC = r.readUE()
        if chromaFormatIDC == 3 {
            _ = r.readBit() // separate_colour_plane_flag
        }
        _ = r.readUE() // bit_depth_luma_minus8
        _ = r.readUE() // bit_depth_chroma_minus8
        _ = r.readBit() // qpprime_y_zero_transform_bypass_flag
        if r.readBit() == 1 { // seq_scaling_matrix_present_flag
            let count = (chromaFormatIDC != 3) ? 8 : 12
            for i in 0..<count {
                if r.readBit() == 1 {
                    r.skipScalingList(size: i < 6 ? 16 : 64)
                }
            }
        }
    }

    _ = r.readUE() // log2_max_frame_num_minus4
    let pocType = r.readUE()
    if pocType == 0 {
        _ = r.readUE() // log2_max_pic_order_cnt_lsb_minus4
    } else if pocType == 1 {
        _ = r.readBit() // delta_pic_order_always_zero_flag
        _ = r.readSE()  // offset_for_non_ref_pic
        _ = r.readSE()  // offset_for_top_to_bottom_field
        let numCycle = r.readUE()
        if numCycle > 256 { return spsNALU }
        for _ in 0..<numCycle {
            _ = r.readSE()
        }
    }

    let maxNumRefFrames = r.readUE()
    _ = r.readBit() // gaps_in_frame_num_value_allowed_flag
    _ = r.readUE()  // pic_width_in_mbs_minus1
    _ = r.readUE()  // pic_height_in_map_units_minus1
    let frameMbsOnly = r.readBit()
    if frameMbsOnly == 0 {
        _ = r.readBit() // mb_adaptive_frame_field_flag
    }
    _ = r.readBit() // direct_8x8_inference_flag
    if r.readBit() == 1 { // frame_cropping_flag
        _ = r.readUE()
        _ = r.readUE()
        _ = r.readUE()
        _ = r.readUE()
    }

    let vuiFlagBitPos = r.bitPos
    let vuiPresent = r.readBit()
    if r.overflow || vuiPresent == 1 {
        return spsNALU
    }

    var w = H264BitWriter()
    for i in 0..<vuiFlagBitPos {
        let bit = UInt32((rbsp[i >> 3] >> (7 - (i & 7))) & 1)
        w.writeBit(bit)
    }
    w.writeBit(1) // vui_parameters_present_flag = 1
    w.writeBit(0) // aspect_ratio_info_present_flag
    w.writeBit(0) // overscan_info_present_flag
    w.writeBit(0) // video_signal_type_present_flag
    w.writeBit(0) // chroma_loc_info_present_flag
    w.writeBit(0) // timing_info_present_flag
    w.writeBit(0) // nal_hrd_parameters_present_flag
    w.writeBit(0) // vcl_hrd_parameters_present_flag
    w.writeBit(0) // pic_struct_present_flag
    w.writeBit(1) // bitstream_restriction_flag = 1
    w.writeBit(1) // motion_vectors_over_pic_boundaries_flag = 1
    w.writeUE(0)  // max_bytes_per_pic_denom
    w.writeUE(0)  // max_bits_per_mb_denom
    w.writeUE(16) // log2_max_mv_length_horizontal
    w.writeUE(16) // log2_max_mv_length_vertical
    w.writeUE(0)  // max_num_reorder_frames = 0 (ZERO decoder reorder delay!)
    w.writeUE(max(1, maxNumRefFrames)) // max_dec_frame_buffering
    w.finishRBSP()

    var out: [UInt8] = [spsNALU[0]]
    out.append(contentsOf: addEmulationPrevention(w.bytes))
    return out
}

final class StreamOutputHandler: NSObject, SCStreamOutput, SCStreamDelegate {
    private var audio = StereoIMA()
    private var opus: StereoOpus?
    let encoder: VideoEncoder
    init(encoder: VideoEncoder, opus: Bool) {
        self.opus = opus ? StereoOpus() : nil
        self.encoder = encoder
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        if type == .audio && sampleBuffer.isValid {
            if let opus, opus.consume(sampleBuffer, emit: { encoder.writeFrame($0, flags: 0x81) }) { return }
            opus = nil
            audio.consume(sampleBuffer) { encoder.writeFrame($0, flags: 0x80) }
            return
        }
        guard type == .screen, sampleBuffer.isValid else { return }
        guard let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
              let statusRaw = attachments.first?[.status] as? Int,
              let status = SCFrameStatus(rawValue: statusRaw),
              status == .complete else { return }
        guard let pixelBuffer = CMSampleBufferGetImageBuffer(sampleBuffer) else { return }
        let pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer)
        encoder.encode(pixelBuffer: pixelBuffer, pts: pts)
    }

    func stream(_ stream: SCStream, didStopWithError error: Error) {
        fputs("[visor-capture] stream stopped: \(error.localizedDescription)\n", stderr)
        Darwin.exit(1)
    }
}

// === Ultra-low-latency Native CoreGraphics Input Engine (<0.5ms per event!) ===

private let macKeyMap: [String: CGKeyCode] = [
    "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
    "b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
    "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26,
    "-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35,
    "enter": 36, "return": 36, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42,
    ",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "tab": 48, "space": 49, "`": 50, "grave": 50, "backtick": 50,
    "backspace": 51, "delete": 51, "esc": 53, "escape": 53,
    "caps": 57, "capslock": 57, "del": 117, "forwarddelete": 117,
    "home": 115, "pageup": 116, "end": 119, "pagedown": 121,
    "left": 123, "right": 124, "down": 125, "up": 126,
    "f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
    "f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111
]

struct InputCmd: Decodable {
    let action: String
    let display: Int?
    var x: Double?
    var y: Double?
    var dx_pt: Double?
    var dy_pt: Double?
    var dy: Int32?
    var dx: Int32?
    let text: String?
    let keys: [String]?
    let no_ack: Bool?
}

@inline(__always)
func warpCursorSmooth(_ pt: CGPoint) {
    CGWarpMouseCursorPosition(pt)
    // Re-associating immediately clears macOS's default post-warp local event suppression timer
    CGAssociateMouseAndMouseCursorPosition(boolean_t(1))
}

final class CoalescingInputQueue {
    private let cond = NSCondition()
    private var items: [InputCmd] = []
    private var eof = false
    private let maxItems = 128

    private static func clampScroll(_ v: Int32) -> Int32 {
        return max(-180, min(180, v))
    }

    func push(_ cmd: InputCmd) {
        let kind = cmd.action.lowercased()
        let isNoAck = (cmd.no_ack == true)

        cond.lock()
        defer {
            cond.signal()
            cond.unlock()
        }

        // Drop stale unconsumed no_ack hover move immediately before a discrete click/down
        if kind == "click" || kind == "double_click" || kind == "right_click" || kind == "mouse_down" {
            if let last = items.last, last.no_ack == true, last.action.lowercased() == "move" {
                items.removeLast()
            }
        }

        // Coalesce consecutive unconsumed no_ack continuous events in-place so pipe bursts never build lag
        if isNoAck && !items.isEmpty {
            let lastIdx = items.count - 1
            if items[lastIdx].no_ack == true &&
               (items[lastIdx].display ?? 0) == (cmd.display ?? 0) &&
               items[lastIdx].action.lowercased() == kind {
                if kind == "move" || kind == "mouse_drag" {
                    items[lastIdx].x = cmd.x
                    items[lastIdx].y = cmd.y
                    let sumDx = (items[lastIdx].dx_pt ?? 0) + (cmd.dx_pt ?? 0)
                    let sumDy = (items[lastIdx].dy_pt ?? 0) + (cmd.dy_pt ?? 0)
                    if sumDx != 0 || sumDy != 0 {
                        items[lastIdx].dx_pt = sumDx
                        items[lastIdx].dy_pt = sumDy
                    }
                    return
                }
                if kind == "scroll" {
                    items[lastIdx].x = cmd.x
                    items[lastIdx].y = cmd.y
                    items[lastIdx].dx = Self.clampScroll((items[lastIdx].dx ?? 0) + (cmd.dx ?? 0))
                    items[lastIdx].dy = Self.clampScroll((items[lastIdx].dy ?? 0) + (cmd.dy ?? 0))
                    return
                }
            }
        }

        if items.count >= maxItems {
            if let dropIdx = items.firstIndex(where: {
                let k = $0.action.lowercased()
                return $0.no_ack == true && (k == "move" || k == "mouse_drag" || k == "scroll")
            }) {
                items.remove(at: dropIdx)
            } else if isNoAck && (kind == "move" || kind == "mouse_drag") {
                return
            }
        }
        items.append(cmd)
    }

    func finish() {
        cond.lock()
        eof = true
        cond.broadcast()
        cond.unlock()
    }

    func pop() -> InputCmd? {
        cond.lock()
        defer { cond.unlock() }
        while items.isEmpty && !eof {
            cond.wait()
        }
        if items.isEmpty {
            return nil
        }
        return items.removeFirst()
    }
}

final class CGInputState {
    var axTrusted: Bool = false
    var lastPos: CGPoint?
    var lastDisplay: Int = 0
    var lastEventTime: CFAbsoluteTime = 0
    var lastLeftClickPos: CGPoint? = nil
    var lastLeftClickTime: CFAbsoluteTime = 0
    var lastLeftClickState: Int64 = 0
    var deltaRemX: Double = 0
    var deltaRemY: Double = 0

    func clearClickChain() {
        lastLeftClickPos = nil
        lastLeftClickTime = 0
        lastLeftClickState = 0
    }

    func resetDeltas() {
        deltaRemX = 0
        deltaRemY = 0
    }

    func consumeDelta(rawDx: Double, rawDy: Double) -> (Int64, Int64) {
        deltaRemX += rawDx
        deltaRemY += rawDy
        let ix = Int64(deltaRemX.rounded(.towardZero))
        let iy = Int64(deltaRemY.rounded(.towardZero))
        deltaRemX -= Double(ix)
        deltaRemY -= Double(iy)
        return (ix, iy)
    }

    func updatePos(_ pt: CGPoint, display: Int, now: CFAbsoluteTime) {
        lastPos = pt
        if display > 0 {
            lastDisplay = display
        }
        lastEventTime = now
    }
}

private func findTextInputElementAt(_ pt: CGPoint, frontPid: pid_t) -> (element: AXUIElement, focused: Bool)? {
    let sys = AXUIElementCreateSystemWide()
    var hitRef: AXUIElement?
    guard AXUIElementCopyElementAtPosition(sys, Float(pt.x), Float(pt.y), &hitRef) == .success,
          let hit = hitRef else {
        return nil
    }

    var hitPid: pid_t = 0
    guard AXUIElementGetPid(hit, &hitPid) == .success, hitPid == frontPid else { return nil }
    let textRoles: Set<String> = ["AXTextField", "AXSearchField", "AXComboBox", "AXSecureTextField"]
    guard textRoles.contains(axCopyString(hit, kAXRoleAttribute)) ||
          axCopyString(hit, kAXSubroleAttribute) == "AXSecureTextField" else {
        return nil
    }

    var focusedRef: CFTypeRef?
    let elementFocused = AXUIElementCopyAttributeValue(hit, kAXFocusedAttribute as CFString, &focusedRef) == .success &&
        (focusedRef as? Bool) == true
    let app = AXUIElementCreateApplication(frontPid)
    var focusedElement: CFTypeRef?
    let appFocusMatches = AXUIElementCopyAttributeValue(app, kAXFocusedUIElementAttribute as CFString, &focusedElement) == .success &&
        focusedElement.map { CFEqual($0, hit) } == true
    return (hit, elementFocused || appFocusMatches)
}

private func releaseAllModifiers(src: CGEventSource?) {
    // Post clean modifier-up flagsChanged events for Left/Right Command, Shift, Option, Control
    // so macOS WindowServer never latches synthetic hotkey modifiers onto subsequent clicks/scrolls!
    let modCodes: [CGKeyCode] = [55, 54, 56, 60, 58, 61, 59, 62]
    for code in modCodes {
        if let ev = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: false) {
            ev.type = .flagsChanged
            ev.flags = []
            ev.post(tap: .cghidEventTap)
        }
    }
    if let reset = CGEvent(keyboardEventSource: src, virtualKey: 55, keyDown: false) {
        reset.flags = []
        reset.post(tap: .cghidEventTap)
    }
}

private func postCleanLeftClick(src: CGEventSource?, pt: CGPoint, clickState: Int64 = 1, holdUs: useconds_t = 12_000) {
    if let down = CGEvent(mouseEventSource: src, mouseType: .leftMouseDown, mouseCursorPosition: pt, mouseButton: .left),
       let up = CGEvent(mouseEventSource: src, mouseType: .leftMouseUp, mouseCursorPosition: pt, mouseButton: .left) {
        down.flags = []
        up.flags = []
        down.setIntegerValueField(.mouseEventClickState, value: clickState)
        down.setIntegerValueField(.mouseEventButtonNumber, value: 0)
        up.setIntegerValueField(.mouseEventClickState, value: clickState)
        up.setIntegerValueField(.mouseEventButtonNumber, value: 0)
        down.post(tap: .cghidEventTap)
        usleep(holdUs)
        up.post(tap: .cghidEventTap)
    }
}

func executeCGInput(
    src: CGEventSource?,
    state: CGInputState,
    action: String,
    display: Int,
    x: Double,
    y: Double,
    dxPt: Double?,
    dyPt: Double?,
    dy: Int32,
    dx: Int32,
    keys: [String], text: String = ""
) -> String? {
    if !state.axTrusted {
        if AXIsProcessTrusted() {
            state.axTrusted = true
        } else {
            let opts = [kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary
            _ = AXIsProcessTrustedWithOptions(opts)
            return "NEED_ACCESSIBILITY: 请在「系统设置 → 隐私与安全性 → 辅助功能」中勾选开启 Visor"
        }
    }

    let now = CFAbsoluteTimeGetCurrent()
    let pt = CGPoint(x: x, y: y)
    let displayChanged = display > 0 && state.lastDisplay > 0 && display != state.lastDisplay

    switch action.lowercased() {
    case "move":
        if let prevClick = state.lastLeftClickPos, hypot(pt.x - prevClick.x, pt.y - prevClick.y) > 10.0 {
            state.clearClickChain()
        }
        let prev: CGPoint?
        if let lp = state.lastPos, !displayChanged, (now - state.lastEventTime) < 0.35 {
            prev = lp
        } else {
            prev = CGEvent(source: nil)?.location
        }
        let rawDx: Double
        let rawDy: Double
        if let ddx = dxPt, let ddy = dyPt, (ddx != 0 || ddy != 0) {
            if let p = prev, (abs((x - p.x) - ddx) > 2.5 || abs((y - p.y) - ddy) > 2.5) {
                rawDx = x - p.x
                rawDy = y - p.y
            } else {
                rawDx = ddx
                rawDy = ddy
            }
        } else if let p = prev {
            rawDx = x - p.x
            rawDy = y - p.y
        } else {
            rawDx = 0
            rawDy = 0
        }
        if displayChanged || state.lastPos == nil {
            warpCursorSmooth(pt)
            state.resetDeltas()
        }
        let (ix, iy) = state.consumeDelta(rawDx: rawDx, rawDy: rawDy)
        if let ev = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            ev.flags = []
            if ix != 0 { ev.setIntegerValueField(.mouseEventDeltaX, value: ix) }
            if iy != 0 { ev.setIntegerValueField(.mouseEventDeltaY, value: iy) }
            ev.post(tap: .cghidEventTap)
        }
        state.updatePos(pt, display: display, now: now)

    case "mouse_down":
        state.clearClickChain()
        state.resetDeltas()
        activateWindowOwnerAt(pt)
        warpCursorSmooth(pt)
        if let hover = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            hover.post(tap: .cghidEventTap)
        }
        usleep(4_000)
        if let ev = CGEvent(mouseEventSource: src, mouseType: .leftMouseDown, mouseCursorPosition: pt, mouseButton: .left) {
            ev.flags = []
            ev.setIntegerValueField(.mouseEventClickState, value: 1)
            ev.setIntegerValueField(.mouseEventButtonNumber, value: 0)
            ev.post(tap: .cghidEventTap)
        }
        state.updatePos(pt, display: display, now: now)

    case "mouse_drag":
        let prev = state.lastPos ?? CGEvent(source: nil)?.location
        let rawDx: Double
        let rawDy: Double
        if let ddx = dxPt, let ddy = dyPt, (ddx != 0 || ddy != 0) {
            if let p = prev, (abs((x - p.x) - ddx) > 2.5 || abs((y - p.y) - ddy) > 2.5) {
                rawDx = x - p.x
                rawDy = y - p.y
            } else {
                rawDx = ddx
                rawDy = ddy
            }
        } else if let p = prev {
            rawDx = x - p.x
            rawDy = y - p.y
        } else {
            rawDx = 0
            rawDy = 0
        }
        warpCursorSmooth(pt)
        let (ix, iy) = state.consumeDelta(rawDx: rawDx, rawDy: rawDy)
        if let ev = CGEvent(mouseEventSource: src, mouseType: .leftMouseDragged, mouseCursorPosition: pt, mouseButton: .left) {
            ev.flags = []
            ev.setIntegerValueField(.mouseEventClickState, value: 1)
            ev.setIntegerValueField(.mouseEventButtonNumber, value: 0)
            if ix != 0 { ev.setIntegerValueField(.mouseEventDeltaX, value: ix) }
            if iy != 0 { ev.setIntegerValueField(.mouseEventDeltaY, value: iy) }
            ev.post(tap: .cghidEventTap)
        }
        state.updatePos(pt, display: display, now: now)

    case "mouse_up":
        state.clearClickChain()
        if let prev = state.lastPos, hypot(pt.x - prev.x, pt.y - prev.y) > 0.5 {
            let (ix, iy) = state.consumeDelta(rawDx: pt.x - prev.x, rawDy: pt.y - prev.y)
            if let dragEv = CGEvent(mouseEventSource: src, mouseType: .leftMouseDragged, mouseCursorPosition: pt, mouseButton: .left) {
                dragEv.setIntegerValueField(.mouseEventClickState, value: 1)
                dragEv.setIntegerValueField(.mouseEventButtonNumber, value: 0)
                if ix != 0 { dragEv.setIntegerValueField(.mouseEventDeltaX, value: ix) }
                if iy != 0 { dragEv.setIntegerValueField(.mouseEventDeltaY, value: iy) }
                dragEv.post(tap: .cghidEventTap)
            }
        }
        state.resetDeltas()
        if let ev = CGEvent(mouseEventSource: src, mouseType: .leftMouseUp, mouseCursorPosition: pt, mouseButton: .left) {
            ev.flags = []
            ev.setIntegerValueField(.mouseEventClickState, value: 1)
            ev.setIntegerValueField(.mouseEventButtonNumber, value: 0)
            ev.post(tap: .cghidEventTap)
        }
        state.updatePos(pt, display: display, now: now)

    case "click":
        state.resetDeltas()
        let frontPidBefore = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
        activateWindowOwnerAt(pt)
        warpCursorSmooth(pt)
        // Always emit a mouseMoved hover event + brief settle before leftMouseDown so Electron/Chromium/
        // WKWebView/AppKit hit-test tracking areas register pointer entry even right after opening Remote Control.
        if let hover = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            hover.post(tap: .cghidEventTap)
        }
        usleep(3_000)
        postCleanLeftClick(src: src, pt: pt, clickState: 1, holdUs: 12_000)
        state.lastLeftClickPos = pt
        state.lastLeftClickTime = now
        state.lastLeftClickState = 1
        // Give an app activated by the click time to focus the text field itself.
        if let frontPidAfter = NSWorkspace.shared.frontmostApplication?.processIdentifier,
           frontPidBefore != frontPidAfter {
            usleep(18_000)
            if NSWorkspace.shared.frontmostApplication?.processIdentifier == frontPidAfter,
               let recheck = findTextInputElementAt(pt, frontPid: frontPidAfter), !recheck.focused {
                _ = AXUIElementSetAttributeValue(recheck.element, kAXFocusedAttribute as CFString, kCFBooleanTrue)
            }
        }
        state.updatePos(pt, display: display, now: now)

    case "double_click":
        state.resetDeltas()
        activateWindowOwnerAt(pt)
        warpCursorSmooth(pt)
        if let hover = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            hover.post(tap: .cghidEventTap)
        }
        usleep(3_000)
        if let prevClick = state.lastLeftClickPos,
           state.lastLeftClickState == 1,
           now - state.lastLeftClickTime <= 0.45,
           hypot(pt.x - prevClick.x, pt.y - prevClick.y) <= 24.0 {
            postCleanLeftClick(src: src, pt: pt, clickState: 2, holdUs: 12_000)
        } else {
            postCleanLeftClick(src: src, pt: pt, clickState: 1, holdUs: 12_000)
            usleep(22_000)
            postCleanLeftClick(src: src, pt: pt, clickState: 2, holdUs: 12_000)
        }
        state.clearClickChain()
        state.updatePos(pt, display: display, now: now)

    case "right_click":
        state.clearClickChain()
        state.resetDeltas()
        activateWindowOwnerAt(pt)
        warpCursorSmooth(pt)
        if let hover = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
            hover.post(tap: .cghidEventTap)
        }
        usleep(3_000)
        if let down = CGEvent(mouseEventSource: src, mouseType: .rightMouseDown, mouseCursorPosition: pt, mouseButton: .right),
           let up = CGEvent(mouseEventSource: src, mouseType: .rightMouseUp, mouseCursorPosition: pt, mouseButton: .right) {
            down.flags = []
            up.flags = []
            down.setIntegerValueField(.mouseEventClickState, value: 1)
            down.setIntegerValueField(.mouseEventButtonNumber, value: 1)
            up.setIntegerValueField(.mouseEventClickState, value: 1)
            up.setIntegerValueField(.mouseEventButtonNumber, value: 1)
            down.post(tap: .cghidEventTap)
            usleep(12_000)
            up.post(tap: .cghidEventTap)
        }
        state.updatePos(pt, display: display, now: now)

    case "scroll":
        state.clearClickChain()
        let prevCursorBeforeExtendedScroll: CGPoint?
        if display > 1, let live = CGEvent(source: nil)?.location,
           CGDisplayBounds(CGMainDisplayID()).contains(live) {
            prevCursorBeforeExtendedScroll = live
        } else {
            prevCursorBeforeExtendedScroll = nil
        }
        let needWarp: Bool
        if prevCursorBeforeExtendedScroll != nil || displayChanged || state.lastPos == nil {
            needWarp = true
        } else if let lp = state.lastPos {
            needWarp = hypot(pt.x - lp.x, pt.y - lp.y) > 2.0
        } else {
            needWarp = true
        }
        if needWarp {
            warpCursorSmooth(pt)
            // Always emit a mouseMoved hover event when scroll target moves so Chromium/Electron/WebKit
            // updates its scrollable hit-test target cleanly even right after closing a popup or switching panes!
            if let hover = CGEvent(mouseEventSource: src, mouseType: .mouseMoved, mouseCursorPosition: pt, mouseButton: .left) {
                hover.flags = []
                hover.post(tap: .cghidEventTap)
            }
        }
        // Fine 6px pixel-unit scroll paired with fine Android deltas feels brisk & trackpad-smooth
        let pxY = dy * 6
        let pxX = dx * 6
        if let ev = CGEvent(scrollWheelEvent2Source: src, units: .pixel, wheelCount: 2, wheel1: pxY, wheel2: pxX, wheel3: 0) {
            ev.flags = []
            ev.post(tap: .cghidEventTap)
        }
        if let restorePt = prevCursorBeforeExtendedScroll {
            // Keep Mac user's primary-screen cursor undisturbed when phone scrolls the extended display
            warpCursorSmooth(restorePt)
        } else {
            state.updatePos(pt, display: display, now: now)
        }

    case "skydive":
        return dispatchSky(src, mini: keys.first == "skydive_mini", text: text)
    case "hotkey":
        state.clearClickChain()
        var flags: CGEventFlags = []
        var mainKey = ""
        for raw in keys {
            let k = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            switch k {
            case "mission_control":
                let p = Process()
                p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
                p.arguments = ["-a", "Mission Control"]
                try? p.run()
                return nil
            case "skydive":
                wakeSkydiveLauncher(src: src)
                return nil
            case "left_option":
                // Bare Left Option tap (keyCode 58) triggers ChatGPT's bare-modifier-monitor (--key LeftOption).
                if let down = CGEvent(keyboardEventSource: src, virtualKey: 58, keyDown: true),
                   let up = CGEvent(keyboardEventSource: src, virtualKey: 58, keyDown: false) {
                    down.type = .flagsChanged
                    down.flags = .maskAlternate
                    down.post(tap: .cghidEventTap)
                    usleep(70_000)
                    up.type = .flagsChanged
                    up.flags = []
                    up.post(tap: .cghidEventTap)
                }
                return nil
            case "cmd", "command", "meta": flags.insert(.maskCommand)
            case "ctrl", "control": flags.insert(.maskControl)
            case "alt", "opt", "option": flags.insert(.maskAlternate)
            case "shift": flags.insert(.maskShift)
            default: mainKey = k
            }
        }
        // Synthetic CGEvent ctrl+up often leaks into active editors instead of opening Mission Control; launch Mission Control natively!
        if flags == .maskControl && mainKey == "up" {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            p.arguments = ["-a", "Mission Control"]
            try? p.run()
            return nil
        }
        guard let code = macKeyMap[mainKey] else {
            return "Unsupported key: \(mainKey)"
        }
        // Use isolated privateState for synthetic hotkeys AND explicitly release modifier flags
        // so macOS HID state NEVER latches Command/Shift/Control/Option after a shortcut!
        let hkSrc = CGEventSource(stateID: .privateState) ?? src
        var modKeyCodes: [CGKeyCode] = []
        if flags.contains(.maskCommand) { modKeyCodes.append(55) }
        if flags.contains(.maskShift) { modKeyCodes.append(56) }
        if flags.contains(.maskAlternate) { modKeyCodes.append(58) }
        if flags.contains(.maskControl) { modKeyCodes.append(59) }

        if let down = CGEvent(keyboardEventSource: hkSrc, virtualKey: code, keyDown: true),
           let up = CGEvent(keyboardEventSource: hkSrc, virtualKey: code, keyDown: false) {
            down.flags = flags
            up.flags = flags
            down.post(tap: .cghidEventTap)
            usleep(12_000)
            up.post(tap: .cghidEventTap)
            if !modKeyCodes.isEmpty {
                usleep(8_000)
                for mc in modKeyCodes.reversed() {
                    if let rel = CGEvent(keyboardEventSource: src, virtualKey: mc, keyDown: false) {
                        rel.type = .flagsChanged
                        rel.flags = []
                        rel.post(tap: .cghidEventTap)
                    }
                }
            }
        }

    default:
        return "Unknown input action: \(action)"
    }
    return nil
}

private func activateWindowOwnerAt(_ pt: CGPoint) {
    guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
        return
    }
    let selfPid = ProcessInfo.processInfo.processIdentifier
    let frontPid = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
    for info in list {
        guard let layer = info[kCGWindowLayer as String] as? Int, layer == 0,
              let ownerPid = info[kCGWindowOwnerPID as String] as? pid_t,
              ownerPid != selfPid,
              let boundsDict = info[kCGWindowBounds as String] as? NSDictionary,
              let rect = CGRect(dictionaryRepresentation: boundsDict),
              rect.width >= 20, rect.height >= 20,
              rect.contains(pt) else {
            continue
        }
        if ownerPid != frontPid {
            if let app = NSRunningApplication(processIdentifier: ownerPid) {
                if #available(macOS 14.0, *) {
                    app.activate()
                } else {
                    app.activate(options: [.activateIgnoringOtherApps])
                }
                usleep(40_000)
            }
        }
        break
    }
}

private func isSkydiveWindowOnscreen(_ titleFragment: String, pid: pid_t? = nil) -> Bool {
    guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]] else {
        return false
    }
    let needle = titleFragment.lowercased()
    for info in list {
        guard let owner = info[kCGWindowOwnerName as String] as? String,
              owner != "MiniSkydive", owner.lowercased().contains("skydive") else {
            continue
        }
        let name = ((info[kCGWindowName as String] as? String) ?? "").lowercased()
        if let pid, info[kCGWindowOwnerPID as String] as? pid_t != pid { continue }
        if name.contains(needle) {
            return true
        }
    }
    return false
}

private func miniBar(_ pid: pid_t) -> CGRect? {
    let windows = CGWindowListCopyWindowInfo([.optionOnScreenOnly], kCGNullWindowID) as? [[String: Any]]
    for w in windows ?? [] {
        guard w[kCGWindowOwnerName as String] as? String == "MiniSkydive",
              w[kCGWindowOwnerPID as String] as? pid_t == pid,
              (w[kCGWindowAlpha as String] as? Double ?? 0) > 0,
              (w[kCGWindowLayer as String] as? Int ?? -1) >= 0,
              let bounds = w[kCGWindowBounds as String] as? NSDictionary,
              let frame = CGRect(dictionaryRepresentation: bounds),
              frame.height >= 36, frame.width >= 100 else { continue }
        return frame
    }
    return nil
}

// Keep surrogate pairs together even at a 16-unit HID boundary.
private func skyUnicodeChunks(_ text: String) -> [[UniChar]] {
    var chunks: [[UniChar]] = []
    var part: [UniChar] = []
    for scalar in text.unicodeScalars {
        let units = scalar.utf16
        if part.count + units.count > 16 {
            chunks.append(part)
            part = []
        }
        part.append(contentsOf: units)
    }
    if !part.isEmpty { chunks.append(part) }
    return chunks
}

private func dispatchSky(_ src: CGEventSource?, mini: Bool, text: String) -> String? {
    let bundle = mini ? "ai.miniskydive.app" : "com.openai.sky.dive"
    func app() -> NSRunningApplication? {
        NSRunningApplication.runningApplications(withBundleIdentifier: bundle).first
    }
    func space(_ flags: CGEventFlags) {
        for down in [true, false] {
            let event = CGEvent(keyboardEventSource: src, virtualKey: 49, keyDown: down)
            event?.flags = flags
            event?.post(tap: .cghidEventTap)
            usleep(12_000)
        }
    }
    let cold = app() == nil
    if mini && cold {
        for args in [["-b", bundle], ["/Applications/MiniSkydive.app"]] {
            let open = Process()
            open.executableURL = URL(fileURLWithPath: "/usr/bin/open")
            open.arguments = args
            do { try open.run(); open.waitUntilExit() } catch { continue }
            if open.terminationStatus == 0 { break }
        }
    } else if !mini {
        wakeSkydiveLauncher(src: src)
    }
    for _ in 0..<60 {
        if app()?.isFinishedLaunching == true { break }
        usleep(50_000)
    }
    if cold && mini { usleep(200_000) }
    guard let target = app(), target.isFinishedLaunching else { return "sky_unavailable" }
    let pid = target.processIdentifier
    if text.isEmpty {
        if mini { space(.maskControl) }
        return nil
    }
    if mini && miniBar(pid) == nil { space(.maskAlternate) }
    for _ in 0..<40 {
        if mini ? miniBar(pid) != nil : isSkydiveWindowOnscreen("launcher") { break }
        usleep(50_000)
    }
    let bar = miniBar(pid)
    guard mini ? bar != nil : isSkydiveWindowOnscreen("launcher") else { return "sky_hidden" }
    if #available(macOS 14.0, *) { target.activate() }
    else { target.activate(options: [.activateIgnoringOtherApps]) }
    let root = AXUIElementCreateApplication(pid)
    _ = AXUIElementSetAttributeValue(root, "AXManualAccessibility" as CFString, kCFBooleanTrue)
    func isField(_ el: AXUIElement) -> Bool {
        var owner: pid_t = 0
        guard AXUIElementGetPid(el, &owner) == .success, owner == pid,
              ["AXTextField", "AXTextArea"].contains(axCopyString(el, kAXRoleAttribute)),
              let frame = axCopyFrame(el) else { return false }
        if let bar {
            let placeholder = axCopyString(el, kAXPlaceholderValueAttribute)
            return bar.intersects(frame) && (placeholder.lowercased().contains("miniskydive") ||
                (placeholder.isEmpty && bar.height < 240))
        }
        var window: CFTypeRef?
        guard AXUIElementCopyAttributeValue(el, kAXWindowAttribute as CFString, &window) == .success,
              let window else { return false }
        return axCopyString(window as! AXUIElement, kAXTitleAttribute).lowercased().contains("launcher")
    }
    func active() -> Bool {
        !target.isTerminated && NSWorkspace.shared.frontmostApplication?.processIdentifier == pid
    }
    func visible() -> Bool {
        mini ? miniBar(pid) != nil : isSkydiveWindowOnscreen("launcher", pid: pid)
    }
    var field: AXUIElement?
    for attempt in 0..<10 {
        usleep(50_000)
        guard active() else { continue }
        if let focused = focusedAXElement(), isField(focused) {
            field = focused
            break
        }
        if attempt % 3 != 0 { continue }
        var queue = [root]
        for _ in 0..<128 {
            guard let el = queue.popLast() else { break }
            if isField(el) {
                _ = AXUIElementSetAttributeValue(el, kAXFocusedAttribute as CFString, kCFBooleanTrue)
                break
            }
            queue.append(contentsOf: axCopyChildren(el))
        }
    }
    // Electron may expose only a launcher window. Reject a known different window or field.
    func correctFocus() -> Bool {
        guard active(), visible() else { return false }
        if let field {
            guard let focused = focusedAXElement() else { return false }
            return CFEqual(field, focused) && isField(focused)
        }
        guard !mini else { return false }
        var ref: CFTypeRef?
        if AXUIElementCopyAttributeValue(root, kAXFocusedWindowAttribute as CFString, &ref) == .success,
           let ref {
            let title = axCopyString(ref as! AXUIElement, kAXTitleAttribute).lowercased()
            if !title.isEmpty && !title.contains("launcher") { return false }
        }
        if let focused = focusedAXElement() {
            var owner: pid_t = 0
            guard AXUIElementGetPid(focused, &owner) == .success, owner == pid else { return false }
            if axCopyString(focused, kAXSubroleAttribute) == "AXSecureTextField" { return false }
        }
        return true
    }
    func key(_ code: CGKeyCode, flags: CGEventFlags = [], units: [UniChar] = []) -> Bool {
        guard active(),
              let down = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: true),
              let up = CGEvent(keyboardEventSource: src, virtualKey: code, keyDown: false) else { return false }
        for event in [down, up] {
            event.flags = flags
            if !units.isEmpty {
                units.withUnsafeBufferPointer { buffer in
                    event.keyboardSetUnicodeString(stringLength: buffer.count, unicodeString: buffer.baseAddress!)
                }
            }
            event.post(tap: .cghidEventTap)
        }
        usleep(5_000)
        return true
    }
    guard correctFocus(), key(0, flags: .maskCommand), correctFocus(), key(51) else { return "sky_focus" }
    for chunk in skyUnicodeChunks(text) {
        guard correctFocus(), key(0, units: chunk) else { return "sky_focus" }
    }
    usleep(60_000)
    guard correctFocus() else { return "sky_focus" }
    if let field {
        var value: CFTypeRef?
        if AXUIElementCopyAttributeValue(field, kAXValueAttribute as CFString, &value) == .success,
           let actual = value as? String, actual != text { return "sky_verify" }
    }
    return correctFocus() && key(36) ? nil : "sky_return"
}

private func wakeSkydiveLauncher(src: CGEventSource?) {
    // 1. If Skydive Launcher is already onscreen, simply ensure Skydive is active.
    if isSkydiveWindowOnscreen("launcher") {
        if let app = NSRunningApplication.runningApplications(withBundleIdentifier: "com.openai.sky.dive").first {
            if #available(macOS 14.0, *) { app.activate() } else { app.activate(options: [.activateIgnoringOtherApps]) }
        }
        fputs("[skydive] launcher already onscreen\n", stderr)
        return
    }

    // 2. Ask macOS to reopen/launch Skydive.app (triggers applicationShouldHandleReopen:hasVisibleWindows:).
    let openProc = Process()
    openProc.executableURL = URL(fileURLWithPath: "/usr/bin/open")
    if NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.openai.sky.dive") != nil {
        openProc.arguments = ["-b", "com.openai.sky.dive"]
    } else {
        let homeApp = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent(".codex/skydive/Skydive.app").path
        openProc.arguments = [homeApp]
    }
    try? openProc.run()
    openProc.waitUntilExit()
    usleep(160_000)

    var launcherUp = isSkydiveWindowOnscreen("launcher")
    let setupUp = isSkydiveWindowOnscreen("set up")
    // 3. Fallback to Option+Space (Skydive's CarbonHotKey) if reopen didn't pop the launcher bar directly.
    if !launcherUp && !setupUp {
        if let down = CGEvent(keyboardEventSource: src, virtualKey: 49, keyDown: true),
           let up = CGEvent(keyboardEventSource: src, virtualKey: 49, keyDown: false) {
            down.flags = .maskAlternate
            up.flags = .maskAlternate
            down.post(tap: .cghidEventTap)
            usleep(12_000)
            up.post(tap: .cghidEventTap)
        }
        usleep(120_000)
        launcherUp = isSkydiveWindowOnscreen("launcher")
    }
    fputs("[skydive] wake done launcher=\(launcherUp) setup=\(setupUp)\n", stderr)
}

private func focusedAXElement() -> AXUIElement? {
    let sys = AXUIElementCreateSystemWide()
    var focusedRef: CFTypeRef?
    if AXUIElementCopyAttributeValue(sys, kAXFocusedUIElementAttribute as CFString, &focusedRef) == .success,
       let raw = focusedRef {
        return (raw as! AXUIElement)
    }
    var appRef: CFTypeRef?
    if AXUIElementCopyAttributeValue(sys, kAXFocusedApplicationAttribute as CFString, &appRef) == .success,
       let rawApp = appRef {
        let appElem = rawApp as! AXUIElement
        var appFocused: CFTypeRef?
        if AXUIElementCopyAttributeValue(appElem, kAXFocusedUIElementAttribute as CFString, &appFocused) == .success,
           let raw = appFocused {
            return (raw as! AXUIElement)
        }
    }
    return nil
}

private func isFocusedElementTextInput(at clickPt: CGPoint) -> Bool {
    guard AXIsProcessTrusted() else { return false }
    guard let elem = focusedAXElement() else { return false }

    // CRITICAL: Only trigger auto-keyboard if the user ACTUALLY clicked inside the focused text input's bounds!
    // Clicking a nearby "Send" button, link, video, or blank space while the text box retains AX focus must NOT bounce the keyboard back up.
    var posRef: CFTypeRef?
    var szRef: CFTypeRef?
    var elemRect: CGRect? = nil
    if AXUIElementCopyAttributeValue(elem, kAXPositionAttribute as CFString, &posRef) == .success,
       AXUIElementCopyAttributeValue(elem, kAXSizeAttribute as CFString, &szRef) == .success,
       let pVal = posRef, let sVal = szRef {
        var pt = CGPoint.zero
        var sz = CGSize.zero
        if AXValueGetValue(pVal as! AXValue, .cgPoint, &pt),
           AXValueGetValue(sVal as! AXValue, .cgSize, &sz),
           sz.width > 4, sz.height > 4 {
            elemRect = CGRect(origin: pt, size: sz)
        }
    }
    if let rect = elemRect, !rect.insetBy(dx: -14, dy: -14).contains(clickPt) {
        return false
    }

    var roleRef: CFTypeRef?
    let role = (AXUIElementCopyAttributeValue(elem, kAXRoleAttribute as CFString, &roleRef) == .success)
        ? (roleRef as? String ?? "")
        : ""
    var subroleRef: CFTypeRef?
    let subrole = (AXUIElementCopyAttributeValue(elem, kAXSubroleAttribute as CFString, &subroleRef) == .success)
        ? (subroleRef as? String ?? "")
        : ""

    if subrole == "AXSearchField" || subrole == "AXSecureTextField" || subrole == "AXTextField" {
        return true
    }

    switch role {
    case "AXTextField", "AXSearchField", "AXComboBox", "AXSecureTextField":
        return true
    case "AXTextArea":
        var settable: DarwinBoolean = false
        if AXUIElementIsAttributeSettable(elem, kAXValueAttribute as CFString, &settable) == .success,
           !settable.boolValue {
            return false
        }
        if let rect = elemRect, rect.height > 420 {
            return false
        }
        return true
    case "AXGroup":
        var editableRef: CFTypeRef?
        if AXUIElementCopyAttributeValue(elem, "AXEditable" as CFString, &editableRef) == .success,
           let editable = editableRef as? Bool, editable,
           let rect = elemRect, rect.height > 0 && rect.height <= 320 {
            return true
        }
        return false
    default:
        return false
    }
}

func runPersistentInputDaemon() -> Never {
    let src = CGEventSource(stateID: .hidSystemState)
    // Eliminate macOS default 250ms post-warp local event suppression so continuous drag/move never hitches!
    src?.localEventsSuppressionInterval = 0.0
    CGAssociateMouseAndMouseCursorPosition(boolean_t(1))
    if AXIsProcessTrusted() {
        releaseAllModifiers(src: src)
    }
    let state = CGInputState()
    let queue = CoalescingInputQueue()
    let stdoutLock = NSLock()

    func writeReply(_ msg: String) {
        stdoutLock.lock()
        fputs(msg, stdout)
        fflush(stdout)
        stdoutLock.unlock()
    }

    // Dedicated high-priority stdin reader drains the OS pipe immediately and coalesces
    // redundant no_ack move/mouse_drag/scroll lines in memory so WindowServer hiccups never build lag.
    DispatchQueue.global(qos: .userInteractive).async {
        let decoder = JSONDecoder()
        while let line = readLine() {
            let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { continue }
            guard let data = trimmed.data(using: .utf8),
                  let cmd = try? decoder.decode(InputCmd.self, from: data) else {
                writeReply("ERR:invalid_json\n")
                continue
            }
            if cmd.action == "hello" {
                let trusted = AXIsProcessTrusted()
                writeReply(trusted ? "OK:V2:AX\n" : "OK:V2:NOAX\n")
                continue
            }
            queue.push(cmd)
        }
        queue.finish()
    }

    while let cmd = queue.pop() {
        if cmd.action.lowercased() == "cursor_pos" {
            if let loc = CGEvent(source: nil)?.location {
                writeReply(String(format: "POS:%.2f,%.2f\n", loc.x, loc.y))
            } else {
                writeReply("ERR:no_cursor\n")
            }
            continue
        }
        let err = executeCGInput(
            src: src,
            state: state,
            action: cmd.action,
            display: cmd.display ?? 0,
            x: cmd.x ?? 0,
            y: cmd.y ?? 0,
            dxPt: cmd.dx_pt,
            dyPt: cmd.dy_pt,
            dy: cmd.dy ?? -5,
            dx: cmd.dx ?? 0,
            keys: cmd.keys ?? [], text: cmd.text ?? ""
        )
        if cmd.no_ack == true {
            continue
        }
        if let err = err {
            writeReply("ERR:\(err)\n")
        } else if cmd.action == "click" || cmd.action == "double_click" {
            usleep(85_000)
            let clickPt = CGPoint(x: cmd.x ?? 0, y: cmd.y ?? 0)
            writeReply(isFocusedElementTextInput(at: clickPt) ? "OK:TEXT\n" : "OK:NONE\n")
        } else {
            writeReply("OK\n")
        }
    }
    Darwin.exit(0)
}

func runNativeInputMode(args: [String]) -> Never {
    let action = args.count > 2 ? args[2].lowercased() : ""
    var x: Double = 0
    var y: Double = 0
    var dy: Int32 = -5
    var dx: Int32 = 0
    var keysRaw = ""
    var i = 3
    while i < args.count {
        switch args[i] {
        case "--x":
            if i + 1 < args.count { x = Double(args[i + 1]) ?? 0; i += 1 }
        case "--y":
            if i + 1 < args.count { y = Double(args[i + 1]) ?? 0; i += 1 }
        case "--dy":
            if i + 1 < args.count { dy = Int32(args[i + 1]) ?? -5; i += 1 }
        case "--dx":
            if i + 1 < args.count { dx = Int32(args[i + 1]) ?? 0; i += 1 }
        case "--keys":
            if i + 1 < args.count { keysRaw = args[i + 1]; i += 1 }
        default:
            break
        }
        i += 1
    }
    let src = CGEventSource(stateID: .hidSystemState)
    src?.localEventsSuppressionInterval = 0.0
    CGAssociateMouseAndMouseCursorPosition(boolean_t(1))
    let state = CGInputState()
    let keys = keysRaw.split(separator: ",").map { String($0) }
    if let err = executeCGInput(src: src, state: state, action: action, display: 0, x: x, y: y, dxPt: nil, dyPt: nil, dy: dy, dx: dx, keys: keys) {
        fputs("\(err)\n", stderr)
        Darwin.exit(err.hasPrefix("NEED_ACCESSIBILITY") ? 42 : 2)
    }
    Darwin.exit(0)
}

struct CanonicalDisplay: Encodable {
    let index: Int
    let display_id: UInt32
    let name: String
    let x: Double
    let y: Double
    let width: Double
    let height: Double
}

// Keep short-lived probes out of AppKit so LaunchServices doesn't add a Dock tile.
private typealias CreateDisplayInfo = @convention(c) (CGDirectDisplayID) -> Unmanaged<CFDictionary>?
private let createDisplayInfo: CreateDisplayInfo? = {
    guard let handle = dlopen("/System/Library/Frameworks/CoreDisplay.framework/CoreDisplay", RTLD_LAZY),
          let symbol = dlsym(handle, "CoreDisplay_DisplayCreateInfoDictionary") else { return nil }
    return unsafeBitCast(symbol, to: CreateDisplayInfo.self)
}()

private func displayProductName(_ id: CGDirectDisplayID) -> String? {
    guard let info = createDisplayInfo?(id)?.takeRetainedValue() as? [String: Any],
          let names = info["DisplayProductName"] as? [String: String] else { return nil }
    let locales = names.keys.sorted().filter { names[$0]?.isEmpty == false }
    guard let key = Bundle.preferredLocalizations(from: locales).first ?? locales.first else { return nil }
    return names[key]
}

func orderedCanonicalDisplays() -> [CanonicalDisplay] {
    var count: UInt32 = 0
    guard CGGetActiveDisplayList(0, nil, &count) == .success, count > 0 else { return [] }
    var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
    guard CGGetActiveDisplayList(UInt32(ids.count), &ids, &count) == .success else { return [] }
    ids = Array(ids.prefix(Int(count)))
    // Keep the system order of secondary displays across listing, AX input and capture.
    if let main = ids.firstIndex(of: CGMainDisplayID()), main != 0 {
        ids.insert(ids.remove(at: main), at: 0)
    }
    var out: [CanonicalDisplay] = []
    for (i, did) in ids.enumerated() {
        let b = CGDisplayBounds(did)
        let name = displayProductName(did) ?? "Display \(i + 1)"
        out.append(CanonicalDisplay(
            index: out.count + 1,
            display_id: did,
            name: name,
            x: Double(b.origin.x),
            y: Double(b.origin.y),
            width: Double(b.size.width),
            height: Double(b.size.height)
        ))
    }
    return out
}

func runListDisplaysMode() -> Never {
    let list = orderedCanonicalDisplays()
    if let data = try? JSONEncoder().encode(list), let str = String(data: data, encoding: .utf8) {
        print(str)
    } else {
        print("[]")
    }
    Darwin.exit(0)
}

struct AXElementOut: Codable {
    let id: Int
    let role: String
    let label: String
    let value: String
    let cx: Double
    let cy: Double
    let x: Double
    let y: Double
    let w: Double
    let h: Double
}

struct AXTreeOut: Codable {
    let app: String
    let window: String
    let display: Int
    let trusted: Bool
    let elements: [AXElementOut]
}

private func axCopyString(_ el: AXUIElement, _ attr: String) -> String {
    var val: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(el, attr as CFString, &val)
    guard err == .success, let v = val else { return "" }
    if let s = v as? String {
        return s.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    return ""
}

private func axCopyFrame(_ el: AXUIElement) -> CGRect? {
    var posRef: CFTypeRef?
    var sizeRef: CFTypeRef?
    guard AXUIElementCopyAttributeValue(el, kAXPositionAttribute as CFString, &posRef) == .success,
          AXUIElementCopyAttributeValue(el, kAXSizeAttribute as CFString, &sizeRef) == .success,
          let pVal = posRef, let sVal = sizeRef,
          CFGetTypeID(pVal) == AXValueGetTypeID(),
          CFGetTypeID(sVal) == AXValueGetTypeID() else {
        return nil
    }
    var pt = CGPoint.zero
    var sz = CGSize.zero
    guard AXValueGetValue(pVal as! AXValue, .cgPoint, &pt),
          AXValueGetValue(sVal as! AXValue, .cgSize, &sz) else {
        return nil
    }
    if sz.width < 6 || sz.height < 6 { return nil }
    return CGRect(origin: pt, size: sz)
}

private func axCopyChildren(_ el: AXUIElement) -> [AXUIElement] {
    var ref: CFTypeRef?
    if AXUIElementCopyAttributeValue(el, kAXVisibleChildrenAttribute as CFString, &ref) == .success,
       let arr = ref as? [AXUIElement], !arr.isEmpty {
        return arr
    }
    ref = nil
    if AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &ref) == .success,
       let arr = ref as? [AXUIElement] {
        return arr
    }
    return []
}

private func axClipText(_ s: String, maxLen: Int) -> String {
    let cleaned = s.replacingOccurrences(of: "\n", with: " ")
        .replacingOccurrences(of: "\r", with: " ")
        .trimmingCharacters(in: .whitespacesAndNewlines)
    if cleaned.count <= maxLen { return cleaned }
    return String(cleaned.prefix(maxLen - 1)) + "…"
}

private func axFriendlyRole(_ role: String, subrole: String) -> String? {
    if subrole == "AXSecureTextField" { return "password" }
    switch role {
    case "AXButton": return "button"
    case "AXTextField": return "textfield"
    case "AXTextArea": return "textarea"
    case "AXSearchField": return "search"
    case "AXComboBox": return "combobox"
    case "AXLink": return "link"
    case "AXTab", "AXRadioButton": return "tab"
    case "AXCheckBox": return "checkbox"
    case "AXPopUpButton", "AXMenuButton": return "dropdown"
    case "AXMenuItem": return "menuitem"
    case "AXSlider": return "slider"
    case "AXSwitch": return "switch"
    case "AXDisclosureTriangle": return "toggle"
    case "AXRow", "AXCell": return "item"
    default: return nil
    }
}

func runAXTreeMode(args: [String]) -> Never {
    var displayIdx = 1
    var maxElements = 55
    var i = 2
    while i < args.count {
        switch args[i] {
        case "-d", "--display":
            if i + 1 < args.count, let v = Int(args[i + 1]) { displayIdx = max(1, v); i += 1 }
        case "--max-elements":
            if i + 1 < args.count, let v = Int(args[i + 1]) { maxElements = max(10, min(90, v)); i += 1 }
        default:
            break
        }
        i += 1
    }

    let displays = orderedCanonicalDisplays()
    let targetDisp: CanonicalDisplay
    if !displays.isEmpty {
        let clamped = min(max(0, displayIdx - 1), displays.count - 1)
        targetDisp = displays[clamped]
    } else {
        targetDisp = CanonicalDisplay(index: 1, display_id: CGMainDisplayID(), name: "Main", x: 0, y: 0, width: 1440, height: 900)
    }
    let dispRect = CGRect(x: targetDisp.x, y: targetDisp.y, width: max(1, targetDisp.width), height: max(1, targetDisp.height))

    let frontApp = NSWorkspace.shared.frontmostApplication
    let appName = frontApp?.localizedName ?? ""
    let trusted = AXIsProcessTrusted()
    guard trusted, let pid = frontApp?.processIdentifier else {
        let out = AXTreeOut(app: appName, window: "", display: targetDisp.index, trusted: trusted, elements: [])
        if let data = try? JSONEncoder().encode(out), let s = String(data: data, encoding: .utf8) { print(s) }
        Darwin.exit(0)
    }

    let appEl = AXUIElementCreateApplication(pid)
    var roots: [AXUIElement] = []
    var winTitle = ""

    var focusedWinRef: CFTypeRef?
    if AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &focusedWinRef) == .success,
       let fw = focusedWinRef {
        let winEl = fw as! AXUIElement
        winTitle = axClipText(axCopyString(winEl, kAXTitleAttribute), maxLen: 60)
        roots.append(winEl)
    }
    if roots.isEmpty {
        var winsRef: CFTypeRef?
        if AXUIElementCopyAttributeValue(appEl, kAXWindowsAttribute as CFString, &winsRef) == .success,
           let wins = winsRef as? [AXUIElement], let first = wins.first {
            winTitle = axClipText(axCopyString(first, kAXTitleAttribute), maxLen: 60)
            roots.append(first)
        }
    }

    let deadline = CFAbsoluteTimeGetCurrent() + 0.24
    var queue: [(AXUIElement, Int)] = roots.map { ($0, 0) }
    var qHead = 0
    var visited = 0
    let maxVisited = 520
    let maxDepth = 12
    var elements: [AXElementOut] = []

    while qHead < queue.count && elements.count < maxElements && visited < maxVisited {
        if CFAbsoluteTimeGetCurrent() > deadline { break }
        let (node, depth) = queue[qHead]
        qHead += 1
        visited += 1

        let role = axCopyString(node, kAXRoleAttribute)
        let subrole = axCopyString(node, kAXSubroleAttribute)
        let frameOpt = axCopyFrame(node)

        if let friendly = axFriendlyRole(role, subrole: subrole), let frame = frameOpt {
            let inter = frame.intersection(dispRect)
            if !inter.isNull && inter.width >= 8 && inter.height >= 8 &&
               frame.width < dispRect.width * 0.96 && frame.height < dispRect.height * 0.92 {
                var label = axCopyString(node, kAXTitleAttribute)
                if label.isEmpty { label = axCopyString(node, kAXDescriptionAttribute) }
                if label.isEmpty { label = axCopyString(node, kAXHelpAttribute) }
                if label.isEmpty { label = axCopyString(node, "AXPlaceholderValue") }
                var valStr = ""
                if friendly != "password" && (friendly == "textfield" || friendly == "textarea" || friendly == "search" || friendly == "combobox") {
                    valStr = axClipText(axCopyString(node, kAXValueAttribute), maxLen: 40)
                }
                label = axClipText(label, maxLen: 48)

                // Keep text inputs even if unlabeled; for rows/cells require a non-empty label
                let keep = (friendly == "textfield" || friendly == "textarea" || friendly == "search" || friendly == "password" || friendly == "combobox") ||
                           (friendly != "item" || !label.isEmpty)
                if keep && (!label.isEmpty || !valStr.isEmpty || friendly == "textfield" || friendly == "textarea" || friendly == "search" || friendly == "button") {
                    let nx = (Double(inter.origin.x) - targetDisp.x) / dispRect.width
                    let ny = (Double(inter.origin.y) - targetDisp.y) / dispRect.height
                    let nw = Double(inter.width) / dispRect.width
                    let nh = Double(inter.height) / dispRect.height
                    let cx = min(1.0, max(0.0, nx + nw * 0.5))
                    let cy = min(1.0, max(0.0, ny + nh * 0.5))

                    let isDup = elements.contains { e in
                        abs(e.cx - cx) < 0.012 && abs(e.cy - cy) < 0.012 && e.role == friendly
                    }
                    if !isDup {
                        elements.append(AXElementOut(
                            id: elements.count + 1,
                            role: friendly,
                            label: label,
                            value: valStr,
                            cx: (cx * 1000).rounded() / 1000,
                            cy: (cy * 1000).rounded() / 1000,
                            x: (nx * 1000).rounded() / 1000,
                            y: (ny * 1000).rounded() / 1000,
                            w: (nw * 1000).rounded() / 1000,
                            h: (nh * 1000).rounded() / 1000
                        ))
                    }
                }
            }
        }

        if depth < maxDepth {
            let children = axCopyChildren(node)
            for child in children {
                if queue.count >= maxVisited { break }
                queue.append((child, depth + 1))
            }
        }
    }

    let out = AXTreeOut(app: appName, window: winTitle, display: targetDisp.index, trusted: true, elements: elements)
    if let data = try? JSONEncoder().encode(out), let str = String(data: data, encoding: .utf8) {
        print(str)
    } else {
        print("{\"app\":\"\",\"window\":\"\",\"display\":1,\"trusted\":true,\"elements\":[]}")
    }
    Darwin.exit(0)
}

private final class ClipboardDaemon: @unchecked Sendable {
    private static let maxTextBytes = 256 * 1024
    private static let maxImageBytes = 5 * 1024 * 1024
    private static let privateTypes: Set<String> = [
        "org.nspasteboard.ConcealedType",
        "org.nspasteboard.TransientType",
        "org.nspasteboard.AutoGeneratedType",
        "com.agilebits.onepassword",
        "de.petermaurer.TransientPasteboardType"
    ]
    private static let imageTypes: [NSPasteboard.PasteboardType] = [.png, .tiff, .init("public.jpeg")]

    private let queue = DispatchQueue(label: "com.visor.clipboard")
    private let pb = NSPasteboard.general
    private var lastChangeCount = 0
    private var lastWrittenSHA256: String?
    private var lastWriteTime = 0.0

    func run() {
        queue.sync { lastChangeCount = pb.changeCount }
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + .milliseconds(450), repeating: .milliseconds(450))
        timer.setEventHandler { [weak self] in
            autoreleasepool { self?.poll() }
        }
        timer.resume()
        defer { timer.cancel() }
        while let line = readLine() {
            queue.sync {
                autoreleasepool { handle(line) }
            }
        }
    }

    private func poll() {
        let count = pb.changeCount
        guard count != lastChangeCount else { return }
        lastChangeCount = count
        let written = ProcessInfo.processInfo.systemUptime - lastWriteTime < 10 ? lastWrittenSHA256 : nil
        lastWrittenSHA256 = nil
        guard var content = snapshot(includeImage: true), pb.changeCount == count,
              content["sha256"] as? String != written else { return }
        content["event"] = "changed"
        emit(content)
    }

    private func snapshot(includeImage: Bool) -> [String: Any]? {
        let count = pb.changeCount
        guard let types = pb.types,
              !types.contains(where: { Self.privateTypes.contains($0.rawValue) }) else {
            return nil
        }
        if includeImage {
            let availableImages = Self.imageTypes.filter { types.contains($0) }
            for type in availableImages {
                if let data = pb.data(forType: type), let bitmap = NSBitmapImageRep(data: data),
                   let image = encodeImage(bitmap), pb.changeCount == count {
                    return image
                }
            }
            if !availableImages.isEmpty { return nil }
        }
        guard types.contains(.string), let text = pb.string(forType: .string), !text.isEmpty,
              text.utf8.count <= Self.maxTextBytes, pb.changeCount == count else { return nil }
        return ["kind": "text", "text": text, "sha256": Self.digest(Data(text.utf8))]
    }

    private func encodeImage(_ original: NSBitmapImageRep) -> [String: Any]? {
        if let png = original.representation(using: .png, properties: [:]), png.count <= Self.maxImageBytes {
            return imageSnapshot(png, mime: "image/png", bitmap: original)
        }
        if let jpeg = encodeJPEG(original) { return jpeg }
        for maxEdge in [2048, 1440] {
            if let bitmap = resized(original, maxEdge: maxEdge), let jpeg = encodeJPEG(bitmap) {
                return jpeg
            }
        }
        return nil
    }

    private func encodeJPEG(_ bitmap: NSBitmapImageRep) -> [String: Any]? {
        for quality in [0.85, 0.72, 0.55] {
            if let jpeg = bitmap.representation(using: .jpeg, properties: [.compressionFactor: quality]),
               jpeg.count <= Self.maxImageBytes {
                return imageSnapshot(jpeg, mime: "image/jpeg", bitmap: bitmap)
            }
        }
        return nil
    }

    private func resized(_ source: NSBitmapImageRep, maxEdge: Int) -> NSBitmapImageRep? {
        let edge = max(source.pixelsWide, source.pixelsHigh)
        guard edge > maxEdge, let image = source.cgImage else { return nil }
        let scale = Double(maxEdge) / Double(edge)
        let width = max(1, Int((Double(image.width) * scale).rounded()))
        let height = max(1, Int((Double(image.height) * scale).rounded()))
        guard let context = CGContext(data: nil, width: width, height: height, bitsPerComponent: 8,
                                      bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                      bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { return nil }
        let rect = CGRect(x: 0, y: 0, width: width, height: height)
        context.setFillColor(red: 1, green: 1, blue: 1, alpha: 1)
        context.fill(rect)
        context.interpolationQuality = .high
        context.draw(image, in: rect)
        return context.makeImage().map { NSBitmapImageRep(cgImage: $0) }
    }

    private func imageSnapshot(_ data: Data, mime: String, bitmap: NSBitmapImageRep) -> [String: Any] {
        return ["kind": "image", "mime_type": mime, "image_b64": data.base64EncodedString(),
                "width": bitmap.pixelsWide, "height": bitmap.pixelsHigh, "sha256": Self.digest(data)]
    }

    private func handle(_ line: String) {
        guard let request = (try? JSONSerialization.jsonObject(with: Data(line.utf8))) as? [String: Any],
              let id = request["req_id"] as? String else { return }
        var reply: [String: Any] = ["req_id": id, "ok": true]
        switch request["cmd"] as? String {
        case "read":
            let content = snapshot(includeImage: request["include_image"] as? Bool ?? false)
            reply["empty"] = content == nil
            if let content { reply.merge(content) { _, value in value } }
        case "write_text":
            if let text = request["text"] as? String, !text.isEmpty, text.utf8.count <= Self.maxTextBytes {
                pb.clearContents()
                reply["ok"] = pb.setString(text, forType: .string)
                lastChangeCount = pb.changeCount
                lastWrittenSHA256 = Self.digest(Data(text.utf8))
                lastWriteTime = ProcessInfo.processInfo.systemUptime
            } else {
                reply["ok"] = false
            }
        case "write_image":
            reply["ok"] = writeImage(request["image_b64"] as? String)
        default:
            reply["ok"] = false
        }
        emit(reply)
    }

    private func writeImage(_ encoded: String?) -> Bool {
        guard let encoded, encoded.utf8.count <= (Self.maxImageBytes + 2) / 3 * 4,
              let raw = Data(base64Encoded: encoded), !raw.isEmpty, raw.count <= Self.maxImageBytes,
              let image = NSImage(data: raw),
              let bitmap = NSBitmapImageRep(data: raw) ?? image.tiffRepresentation.flatMap({ NSBitmapImageRep(data: $0) }),
              let png = bitmap.representation(using: .png, properties: [:]),
              let tiff = bitmap.tiffRepresentation else { return false }
        pb.clearContents()
        let pngWritten = pb.setData(png, forType: .png)
        let tiffWritten = pb.setData(tiff, forType: .tiff)
        lastChangeCount = pb.changeCount
        lastWrittenSHA256 = Self.digest(raw)
        lastWriteTime = ProcessInfo.processInfo.systemUptime
        return pngWritten && tiffWritten
    }

    private static func digest(_ data: Data) -> String {
        SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
    }

    private func emit(_ message: [String: Any]) {
        guard let raw = try? JSONSerialization.data(withJSONObject: message, options: .withoutEscapingSlashes),
              let line = String(data: raw, encoding: .utf8) else { return }
        fputs(line + "\n", stdout)
        fflush(stdout)
    }
}

// Owned by the capture process. Its windows cannot outlive the pipe owner.
@MainActor
final class PrivacyCurtain {
    private var windows: [NSWindow] = []
    private var generation = 0
    private var lastEsc = -1.0
    private var pressed = false
    private var monitor: Task<Void, Never>?
    private var lastHeartbeat = ProcessInfo.processInfo.systemUptime
    private let stream: SCStream
    private let display: SCDisplay
    private let virtualID: CGDirectDisplayID?

    init(_ stream: SCStream, _ display: SCDisplay, _ virtualID: CGDirectDisplayID?) {
        self.stream = stream
        self.display = display
        self.virtualID = virtualID
    }

    func heartbeat() {
        lastHeartbeat = ProcessInfo.processInfo.systemUptime
        report()
    }

    private var visible = false
    private func report() {
        fputs(visible ? "CURTAIN 1\n" : "CURTAIN 0\n", stderr)
        fflush(stderr)
    }

    func clear() {
        generation += 1
        monitor?.cancel()
        monitor = nil
        windows.forEach { $0.orderOut(nil) }
        windows.removeAll()
        visible = false
        report()
    }

    func enable() async {
        if !windows.isEmpty { report(); return }
        _ = NSApplication.shared
        NSApp.setActivationPolicy(.prohibited)
        let ticket = generation
        let screens = NSScreen.screens.filter {
            ($0.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.uint32Value != virtualID
        }
        guard !screens.isEmpty else { clear(); return }
        for screen in screens {
            let window = NSWindow(contentRect: screen.frame, styleMask: .borderless, backing: .buffered, defer: false)
            window.setFrame(screen.frame, display: false)
            window.backgroundColor = .black
            window.isOpaque = true
            window.hasShadow = false
            window.ignoresMouseEvents = true
            window.level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.screenSaverWindow)) + 1)
            window.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
            let hint = NSTextField(labelWithString: "Visor 远程控制中 · 连按两次 Esc 解除隐私黑屏")
            hint.textColor = NSColor(white: 0.14, alpha: 1)
            hint.sizeToFit()
            hint.setFrameOrigin(NSPoint(x: (screen.frame.width - hint.frame.width)/2, y: 32))
            window.contentView?.addSubview(hint)
            // Register the window with WindowServer before committing the mask.
            window.alphaValue = 0.01
            window.orderFrontRegardless()
            windows.append(window)
        }
        lastHeartbeat = ProcessInfo.processInfo.systemUptime
        lastEsc = -1
        let frames = NSScreen.screens.map { $0.frame }
        monitor = Task { [weak self] in
            while !Task.isCancelled, let self {
                let now = ProcessInfo.processInfo.systemUptime
                let down = CGEventSource.keyState(.hidSystemState, key: 53)
                if down && !pressed {
                    if now - lastEsc <= 0.6 { clear(); return }
                    lastEsc = now
                }
                pressed = down
                if now - lastHeartbeat > 6 || NSScreen.screens.map({ $0.frame }) != frames {
                    clear()
                    return
                }
                try? await Task.sleep(nanoseconds: 15_000_000)
            }
        }
        do {
            let content = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: false)
            guard generation == ticket else { return }
            let ids = Set(windows.map { CGWindowID($0.windowNumber) })
            let excluded = content.windows.filter { ids.contains($0.windowID) }
            guard excluded.count == ids.count else { clear(); return }
            try await stream.updateContentFilter(SCContentFilter(display: display, excludingWindows: excluded))
            guard generation == ticket else { return }
            windows.forEach { $0.sharingType = .none; $0.alphaValue = 1 }
            visible = true
            report()
        } catch {
            if generation == ticket { clear() }
        }
    }
}

#if !MEDIA_TESTS
@main
struct VisorCaptureMain {
    static func main() async {
        signal(SIGPIPE, SIG_IGN)
        if CommandLine.arguments.count >= 2 && CommandLine.arguments[1] == "--list-displays" {
            runListDisplaysMode()
        }
        if CommandLine.arguments.count >= 2 && CommandLine.arguments[1] == "--ax-tree" {
            runAXTreeMode(args: CommandLine.arguments)
        }
        if CommandLine.arguments.count >= 2 && CommandLine.arguments[1] == "--input-daemon" {
            runPersistentInputDaemon()
        }
        if CommandLine.arguments.count >= 3 && CommandLine.arguments[1] == "--input" {
            runNativeInputMode(args: CommandLine.arguments)
        }
        if CommandLine.arguments.dropFirst().first == "--clipboard-daemon" {
            ClipboardDaemon().run()
            return
        }
        let args = CommandLine.arguments
        switch args.dropFirst().first {
        case "--help":
            print("visor-capture [-d display] [-f fps] [-b kbps] [-w width] [--codec hevc|h264] [--audio [--opus]] [--virtual-display WxH@scale] | --mic-sink")
            return
        case "--mic-sink", "--mic-probe":
            guard let uid = loopbackUID() else {
                fputs("[mic] no loopback output (BlackHole, Remote Buddy, UURemote or VB-Cable)\n", stderr)
                exit(2)
            }
            if args[1] == "--mic-sink" { runMicSink(uid) }
            return
        case "--check-perms":
            let ax = AXIsProcessTrusted()
            let sc = CGPreflightScreenCaptureAccess()
            let mic = loopbackUID() != nil
            let disps = orderedCanonicalDisplays()
            struct PermOut: Encodable {
                let accessibility: Bool
                let screen_recording: Bool
                let mic_bridge: Bool
                let displays: [CanonicalDisplay]
            }
            if let data = try? JSONEncoder().encode(PermOut(accessibility: ax, screen_recording: sc, mic_bridge: mic, displays: disps)),
               let str = String(data: data, encoding: .utf8) {
                print(str)
            }
            return
        case "--display-holder" where args.count == 3:
            holdDisplay(args[2])
            return
        default: break
        }
        let cfg = parseArgs()
        let wantsScale4K = cfg.virtual == "scale4k"
        let wantsVirtual = cfg.virtual != nil && !wantsScale4K
        // If Mac PC 2.0 host console already created an active Visor virtual display, reuse it
        // instead of spawning a duplicate second virtual screen.
        let existingVirtualID: CGDirectDisplayID? = wantsVirtual
            ? orderedCanonicalDisplays().first(where: { $0.index > 1 && $0.name.localizedCaseInsensitiveContains("Visor") })?.display_id
            : nil
        let holder = (wantsVirtual && existingVirtualID == nil) ? cfg.virtual.flatMap { DisplayHolder($0) } : nil
        let targetVirtualID: CGDirectDisplayID? = existingVirtualID ?? holder?.id
        if wantsVirtual && targetVirtualID == nil {
            fputs("[visor-capture] virtual display creation rejected, requesting display 1\n", stderr)
        }
        defer { holder?.stop() }
        do {
            var shareable = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
            if let vid = targetVirtualID {
                for _ in 0..<10 where !shareable.displays.contains(where: { $0.displayID == vid }) {
                    try await Task.sleep(nanoseconds: 50_000_000)
                    shareable = try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
                }
            }
            guard !shareable.displays.isEmpty else {
                fputs("[visor-capture] no displays available\n", stderr)
                Darwin.exit(2)
            }
            // Align ScreenCaptureKit displays strictly to the canonical CoreGraphics order.
            // Without this, SCShareableContent.displays returns arbitrary display ID order and clicks hit the wrong monitor!
            let canonical = orderedCanonicalDisplays()
            let scByID = Dictionary(uniqueKeysWithValues: shareable.displays.map { ($0.displayID, $0) })
            var orderedSC: [SCDisplay] = canonical.compactMap { scByID[$0.display_id] }
            for d in shareable.displays where !orderedSC.contains(where: { $0.displayID == d.displayID }) {
                orderedSC.append(d)
            }
            let idx = min(max(0, cfg.displayIndex - 1), orderedSC.count - 1)
            let virtual = targetVirtualID.flatMap { scByID[$0] }
            let virtualCanonicalIndex = targetVirtualID.flatMap { vid in
                canonical.firstIndex(where: { $0.display_id == vid }).map { $0 + 1 }
            }
            let display = virtual ?? orderedSC[cfg.virtual == nil ? idx : 0]
            let resolvedDisplayIndex = virtual != nil ? (virtualCanonicalIndex ?? (idx + 1)) : (cfg.virtual == nil ? (idx + 1) : 1)
            if targetVirtualID != nil && virtual == nil {
                holder?.stop()
                fputs("[visor-capture] virtual display unavailable, using display 1\n", stderr)
            }

            // Use physical Retina pixel dimensions (CGDisplayMode.pixelWidth) instead of low-res logical points!
            var physW = display.width
            var physH = display.height
            if let mode = CGDisplayCopyDisplayMode(display.displayID) {
                if mode.pixelWidth > physW { physW = mode.pixelWidth }
                if mode.pixelHeight > physH { physH = mode.pixelHeight }
            }

            var outW = wantsScale4K ? 3840 : min(physW, cfg.maxWidth)
            var outH = Int(Double(physH) * Double(outW) / Double(max(physW, 1)))
            // H.264/HEVC requires even dimensions
            outW = (outW / 2) * 2
            outH = (outH / 2) * 2

            let encoder = try VideoEncoder(width: Int32(outW), height: Int32(outH), fps: cfg.fps, bitrateKbps: cfg.bitrateKbps, hevc: cfg.hevc)

            let filter = SCContentFilter(display: display, excludingWindows: [])
            let scCfg = SCStreamConfiguration()
            if cfg.audio {
                scCfg.capturesAudio = true
                scCfg.sampleRate = 48000
                scCfg.channelCount = 2
            }
            scCfg.width = outW
            scCfg.height = outH
            scCfg.scalesToFit = true
            scCfg.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(cfg.fps))
            scCfg.showsCursor = true
            // Full-range 0..255 YUV eliminates 16..235 video-range haze and sharpens thin 4K UI/code text
            scCfg.pixelFormat = kCVPixelFormatType_420YpCbCr8BiPlanarFullRange
            scCfg.colorSpaceName = CGColorSpace.sRGB
            // Queue depth 6 prevents ScreenCaptureKit IOSurface starvation during simultaneous 4K60 video decode + capture
            scCfg.queueDepth = 6

            let handler = StreamOutputHandler(encoder: encoder, opus: cfg.opus)
            let stream = SCStream(filter: filter, configuration: scCfg, delegate: handler)
            let queue = DispatchQueue(label: "com.visor.capture.queue", qos: .userInteractive)
            try stream.addStreamOutput(handler, type: .screen, sampleHandlerQueue: queue)
            if cfg.audio {
                try stream.addStreamOutput(handler, type: .audio, sampleHandlerQueue: DispatchQueue(label: "com.visor.audio"))
            }
            fputs("VD_READY \(virtual == nil ? 0 : 1) \(outW) \(outH) \(resolvedDisplayIndex)\n", stderr)

            try await stream.startCapture()
            let curtain = PrivacyCurtain(stream, display, targetVirtualID)
            // Listen on stdin for "K\n" to force an immediate IDR keyframe (on PLI or new viewer)
            DispatchQueue.global(qos: .utility).async {
                while let line = readLine() {
                    let parts = line.split(whereSeparator: { $0.isWhitespace })
                    if line == "I" {
                        encoder.inputActivity()
                    } else if line == "C 1" {
                        Task { @MainActor in await curtain.enable() }
                    } else if line == "C 0" {
                        Task { @MainActor in curtain.clear() }
                    } else if line == "C ?" {
                        Task { @MainActor in curtain.heartbeat() }
                    } else if parts.count == 1 && parts[0].uppercased() == "K" {
                        encoder.requestKeyFrame()
                    } else if parts.count == 2, parts[0] == "B", let kbps = Int(parts[1]) {
                        encoder.updateBitrate(kbps)
                    }
                }
                Darwin.exit(0) // stdin EOF, including abrupt daemon termination
            }

            fputs("[visor-capture] started display=\(cfg.displayIndex) phys=\(physW)x\(physH) out=\(outW)x\(outH)@\(cfg.fps)fps \(cfg.bitrateKbps)kbps \(cfg.hevc ? "HEVC" : "H264")\n", stderr)

            var lastFrontBundle = ""
            while true {
                if let front = NSWorkspace.shared.frontmostApplication {
                    let bid = front.bundleIdentifier ?? ""
                    if !bid.isEmpty && bid != lastFrontBundle {
                        lastFrontBundle = bid
                        let name = (front.localizedName ?? bid).replacingOccurrences(of: "|", with: " ")
                        fputs("APP_ACTIVE \(bid)|\(name)\n", stderr)
                        fflush(stderr)
                    }
                }
                try await Task.sleep(nanoseconds: 550_000_000)
                withExtendedLifetime((stream, handler, holder)) {}
            }
        } catch {
            fputs("[visor-capture] error: \(error.localizedDescription)\n", stderr)
            Darwin.exit(1)
        }
    }
}

#endif
private struct IMAState {
    static let steps = [7,8,9,10,11,12,13,14,16,17,19,21,23,25,28,31,34,37,41,45,50,55,60,66,73,80,88,97,107,118,130,143,157,173,190,209,230,253,279,307,337,371,408,449,494,544,598,658,724,796,876,963,1060,1166,1282,1411,1552,1707,1878,2066,2272,2499,2749,3024,3327,3660,4026,4428,4871,5358,5894,6484,7132,7845,8630,9493,10442,11487,12635,13899,15289,16818,18500,20350,22385,24623,27086,29794,32767]
    static let changes = [-1,-1,-1,-1,2,4,6,8]
    var predictor = 0
    var index = 0

    mutating func header(_ sample: Int, into data: inout Data) {
        predictor = sample
        data.append(contentsOf: [UInt8(truncatingIfNeeded: sample), UInt8(truncatingIfNeeded: sample >> 8), UInt8(index), 0])
    }

    mutating func encode(_ sample: Int) -> UInt8 {
        let step = Self.steps[index]
        var delta = abs(sample - predictor)
        var code = sample < predictor ? 8 : 0
        var change = step >> 3
        for shift in 0...2 {
            let weight = step >> shift
            if delta >= weight {
                code |= 4 >> shift
                delta -= weight
                change += weight
            }
        }
        predictor = Int(Int16(clamping: predictor + (code >= 8 ? -change : change)))
        index = min(88, max(0, index + Self.changes[code & 7]))
        return UInt8(code)
    }
}

// Native AudioToolbox Opus, no external codec or signing dependency.
final class StereoOpus {
    private let converter: AVAudioConverter
    private let input: AVAudioPCMBuffer
    private let packet: AVAudioCompressedBuffer

    init?() {
        var desc = AudioStreamBasicDescription(mSampleRate: 48000, mFormatID: kAudioFormatOpus,
            mFormatFlags: 0, mBytesPerPacket: 0, mFramesPerPacket: 240, mBytesPerFrame: 0,
            mChannelsPerFrame: 2, mBitsPerChannel: 0, mReserved: 0)
        guard let pcm = AVAudioFormat(standardFormatWithSampleRate: 48000, channels: 2),
              let compressed = AVAudioFormat(streamDescription: &desc),
              let converter = AVAudioConverter(from: pcm, to: compressed),
              let input = AVAudioPCMBuffer(pcmFormat: pcm, frameCapacity: 240) else { return nil }
        converter.bitRate = 256000
        self.converter = converter
        self.input = input
        packet = AVAudioCompressedBuffer(format: compressed, packetCapacity: 1,
                                         maximumPacketSize: converter.maximumOutputPacketSize)
    }

    func consume(_ sample: CMSampleBuffer, emit: (Data) -> Void) -> Bool {
        var ok = true
        withStereoSamples(sample) { l, r, stride in
            for i in 0..<sample.numSamples {
                if !append(l[i * stride], r[i * stride + stride - 1], emit: emit) {
                    ok = false
                    break
                }
            }
        }
        return ok
    }

    func append(_ l: Float, _ r: Float, emit: (Data) -> Void) -> Bool {
        let i = Int(input.frameLength)
        input.floatChannelData![0][i] = l.isFinite ? l : 0
        input.floatChannelData![1][i] = r.isFinite ? r : 0
        input.frameLength += 1
        guard input.frameLength == 240 else { return true }
        defer { input.frameLength = 0 }
        var supplied = false
        var error: NSError?
        let status = converter.convert(to: packet, error: &error) { _, state in
            if supplied { state.pointee = .noDataNow; return nil }
            supplied = true
            state.pointee = .haveData
            return self.input
        }
        guard status == .haveData, packet.packetCount == 1, (1...1180).contains(packet.byteLength) else { return false }
        emit(Data(bytes: packet.data, count: Int(packet.byteLength)))
        return true
    }
}

private func withStereoSamples(_ sample: CMSampleBuffer,
    _ body: (UnsafePointer<Float>, UnsafePointer<Float>, Int) -> Void) {
    guard let fmt = sample.formatDescription,
          let asbd = CMAudioFormatDescriptionGetStreamBasicDescription(fmt)?.pointee,
          asbd.mFormatID == kAudioFormatLinearPCM, asbd.mSampleRate == 48000,
          asbd.mChannelsPerFrame == 2, asbd.mBitsPerChannel == 32,
          asbd.mFormatFlags & kAudioFormatFlagIsFloat != 0 else { return }
    let buffers = AudioBufferList.allocate(maximumBuffers: 2)
    defer { free(buffers.unsafeMutablePointer) }
    var block: CMBlockBuffer?
    guard CMSampleBufferGetAudioBufferListWithRetainedBlockBuffer(sample, bufferListSizeNeededOut: nil,
        bufferListOut: buffers.unsafeMutablePointer, bufferListSize: AudioBufferList.sizeInBytes(maximumBuffers: 2),
        blockBufferAllocator: nil, blockBufferMemoryAllocator: nil, flags: 0, blockBufferOut: &block) == noErr else { return }
    defer { withExtendedLifetime(block) {} }
    let stride = buffers.count == 2 ? 1 : 2
    guard buffers.count > 0, buffers.allSatisfy({ Int($0.mDataByteSize) >= sample.numSamples * stride * 4 }),
          let l = buffers[0].mData?.assumingMemoryBound(to: Float.self),
          let r = buffers[buffers.count - 1].mData?.assumingMemoryBound(to: Float.self) else { return }
    body(l, r, stride)
}

private struct StereoIMA {
    var left = IMAState(), right = IMAState()
    var packet = Data(capacity: 487)

    mutating func consume(_ sample: CMSampleBuffer, emit: (Data) -> Void) {
        withStereoSamples(sample) { l, r, stride in
            func pcm(_ f: Float) -> Int { f.isFinite ? Int(max(-32768, min(32767, f * 32768))) : 0 }
            for i in 0..<sample.numSamples {
                let a = pcm(l[i * stride]), b = pcm(r[i * stride + stride - 1])
                if packet.isEmpty {
                    left.header(a, into: &packet)
                    right.header(b, into: &packet)
                } else {
                    packet.append(left.encode(a) | (right.encode(b) << 4))
                }
                if packet.count == 487 {
                    emit(packet)
                    packet.removeAll(keepingCapacity: true)
                }
            }
        }
    }
}

private func loopbackUID() -> CFString? {
    func address(_ selector: AudioObjectPropertySelector, output: Bool = false) -> AudioObjectPropertyAddress {
        AudioObjectPropertyAddress(mSelector: selector, mScope: output ? kAudioObjectPropertyScopeOutput : kAudioObjectPropertyScopeGlobal, mElement: kAudioObjectPropertyElementMain)
    }
    func string(_ id: AudioDeviceID, _ selector: AudioObjectPropertySelector) -> CFString? {
        var addr = address(selector)
        var value: Unmanaged<CFString>?
        var size = UInt32(MemoryLayout.size(ofValue: value))
        guard AudioObjectGetPropertyData(id, &addr, 0, nil, &size, &value) == noErr else { return nil }
        return value?.takeRetainedValue()
    }
    var addr = address(kAudioHardwarePropertyDevices)
    let system = AudioObjectID(kAudioObjectSystemObject)
    var size: UInt32 = 0
    guard AudioObjectGetPropertyDataSize(system, &addr, 0, nil, &size) == noErr, size > 0 else { return nil }
    var ids = [AudioDeviceID](repeating: 0, count: Int(size) / 4)
    guard AudioObjectGetPropertyData(system, &addr, 0, nil, &size, &ids) == noErr else { return nil }
    for match in ["BlackHole", "Remote Buddy", "UURemote", "VB-Cable"] {
        for id in ids {
            var streams = address(kAudioDevicePropertyStreams, output: true)
            guard let name = string(id, kAudioObjectPropertyName), (name as String).localizedCaseInsensitiveContains(match),
                  AudioObjectGetPropertyDataSize(id, &streams, 0, nil, &size) == noErr, size > 0,
                  let uid = string(id, kAudioDevicePropertyDeviceUID) else { continue }
            return uid
        }
    }
    return nil
}

private func runMicSink(_ device: CFString) {
    var format = AudioStreamBasicDescription(mSampleRate: 16000, mFormatID: kAudioFormatLinearPCM,
        mFormatFlags: kLinearPCMFormatFlagIsSignedInteger | kLinearPCMFormatFlagIsPacked,
        mBytesPerPacket: 2, mFramesPerPacket: 1, mBytesPerFrame: 2, mChannelsPerFrame: 1, mBitsPerChannel: 16, mReserved: 0)
    let slots = DispatchSemaphore(value: 6)
    var queue: AudioQueueRef?
    guard AudioQueueNewOutput(&format, { context, q, buffer in
        AudioQueueFreeBuffer(q, buffer)
        if let context { Unmanaged<DispatchSemaphore>.fromOpaque(context).takeUnretainedValue().signal() }
    }, Unmanaged.passUnretained(slots).toOpaque(), nil, nil, 0, &queue) == noErr, let q = queue else {
        fputs("[mic] cannot create output queue\n", stderr)
        exit(3)
    }
    defer { AudioQueueDispose(q, true); withExtendedLifetime(slots) {} }
    var uid = Unmanaged.passUnretained(device)
    guard AudioQueueSetProperty(q, kAudioQueueProperty_CurrentDevice, &uid, UInt32(MemoryLayout.size(ofValue: uid))) == noErr,
          AudioQueueStart(q, nil) == noErr else {
        fputs("[mic] cannot bind loopback output\n", stderr)
        exit(3)
    }
    fputs("MIC_READY\n", stderr)
    var length: UInt16 = 0
    while fread(&length, 2, 1, stdin) == 1 {
        let n = UInt32(UInt16(littleEndian: length))
        guard n > 0, n % 2 == 0, slots.wait(timeout: .now() + 1) == .success else { return }
        var buffer: AudioQueueBufferRef?
        guard AudioQueueAllocateBuffer(q, n, &buffer) == noErr, let buffer else { return }
        buffer.pointee.mAudioDataByteSize = n
        guard fread(buffer.pointee.mAudioData, 1, Int(n), stdin) == Int(n),
              AudioQueueEnqueueBuffer(q, buffer, 0, nil) == noErr else { return }
    }
}

// Keep all private Objective-C calls in a disposable child. A failed init or
// Objective-C exception cannot take down the capturer. Parent exit (including
// SIGTERM/SIGINT) closes the only writer, releasing the display on EOF.
private final class DisplayHolder {
    let process = Process()
    let lifetime = Pipe()
    let id: CGDirectDisplayID

    init?(_ spec: String) {
        let output = Pipe()
        process.executableURL = Bundle.main.executableURL
        process.arguments = ["--display-holder", spec]
        process.standardInput = lifetime
        process.standardOutput = output
        do { try process.run() } catch { return nil }
        var fd = pollfd(fd: output.fileHandleForReading.fileDescriptor, events: Int16(POLLIN), revents: 0)
        guard poll(&fd, 1, 2000) > 0,
              let line = String(data: output.fileHandleForReading.availableData, encoding: .utf8),
              let value = UInt32(line.trimmingCharacters(in: .whitespacesAndNewlines)), value != 0 else {
            if process.isRunning { process.terminate() }
            return nil
        }
        id = value
    }

    func stop() { try? lifetime.fileHandleForWriting.close() }
}

private func holdDisplay(_ spec: String) {
    let fields = spec.components(separatedBy: CharacterSet(charactersIn: "x@"))
    guard fields.count == 3, let w = Int(fields[0]), let h = Int(fields[1]), let scale = Int(fields[2]),
          (320...3840).contains(w), (320...3840).contains(h), (1...2).contains(scale),
          w % scale == 0, h % scale == 0, spec == "\(w)x\(h)@\(scale)",
          let descType = NSClassFromString("CGVirtualDisplayDescriptor") as? NSObject.Type,
          let settingsType = NSClassFromString("CGVirtualDisplaySettings") as? NSObject.Type,
          let modeType = NSClassFromString("CGVirtualDisplayMode"),
          let displayType = NSClassFromString("CGVirtualDisplay") else { return }
    let desc = descType.init(), settings = settingsType.init()
    func set(_ object: NSObject, _ key: String, _ value: Any) -> Bool {
        guard object.responds(to: NSSelectorFromString("set" + key.prefix(1).uppercased() + key.dropFirst() + ":")) else { return false }
        object.setValue(value, forKey: key)
        return true
    }
    guard set(desc, "name", "Visor"), set(desc, "maxPixelsWide", w), set(desc, "maxPixelsHigh", h),
          set(desc, "sizeInMillimeters", NSValue(size: NSSize(width: Double(w) / 8, height: Double(h) / 8))),
          set(desc, "vendorID", 0x494e), set(desc, "productID", 1),
          set(desc, "serialNum", UInt32(getpid())), set(desc, "queue", DispatchQueue.main),
          set(settings, "hiDPI", scale == 2 ? 1 : 0) else { return }

    let modeSel = NSSelectorFromString("initWithWidth:height:refreshRate:")
    let displaySel = NSSelectorFromString("initWithDescriptor:")
    let applySel = NSSelectorFromString("applySettings:")
    guard let modeMethod = class_getInstanceMethod(modeType, modeSel),
          let displayMethod = class_getInstanceMethod(displayType, displaySel),
          let applyMethod = class_getInstanceMethod(displayType, applySel) else { return }
    // init consumes the +1 alloc even on failure. Never let ARC release the
    // uninitialized receiver again if the WindowServer rejects the display.
    func allocate(_ type: AnyClass) -> UnsafeMutableRawPointer? {
        let sel = NSSelectorFromString("alloc")
        guard let method = class_getClassMethod(type, sel) else { return nil }
        typealias Alloc = @convention(c) (AnyClass, Selector) -> UnsafeMutableRawPointer?
        return unsafeBitCast(method_getImplementation(method), to: Alloc.self)(type, sel)
    }
    typealias ModeInit = @convention(c) (UnsafeMutableRawPointer, Selector, UInt, UInt, Double) -> Unmanaged<NSObject>?
    typealias DisplayInit = @convention(c) (UnsafeMutableRawPointer, Selector, NSObject) -> Unmanaged<NSObject>?
    typealias Apply = @convention(c) (NSObject, Selector, NSObject) -> Bool
    let makeMode = unsafeBitCast(method_getImplementation(modeMethod), to: ModeInit.self)
    let makeDisplay = unsafeBitCast(method_getImplementation(displayMethod), to: DisplayInit.self)
    let apply = unsafeBitCast(method_getImplementation(applyMethod), to: Apply.self)
    // Prefer 120Hz ProMotion virtual display on Apple Silicon (gracefully falls back to 60Hz if rejected)
    guard let mode120Obj = allocate(modeType),
          let mode120 = makeMode(mode120Obj, modeSel, UInt(w / scale), UInt(h / scale), 120)?.takeRetainedValue(),
          let mode60Obj = allocate(modeType),
          let mode60 = makeMode(mode60Obj, modeSel, UInt(w / scale), UInt(h / scale), 60)?.takeRetainedValue(),
          let displayObj = allocate(displayType),
          let display = makeDisplay(displayObj, displaySel, desc)?.takeRetainedValue() else { return }
    var applied = set(settings, "modes", [mode120, mode60]) && apply(display, applySel, settings)
    if !applied {
        applied = set(settings, "modes", [mode60]) && apply(display, applySel, settings)
    }
    guard applied, display.responds(to: NSSelectorFromString("displayID")),
          let id = display.value(forKey: "displayID") as? NSNumber, id.uint32Value != 0 else { return }
    print(id.uint32Value)
    fflush(stdout)
    withExtendedLifetime((display, mode120, mode60, desc, settings)) { _ = getchar() }
}
