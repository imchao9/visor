// Run via scripts/test-capture-media.sh. No capture permissions or display needed.
import AVFoundation

@main
struct MediaTests {
    static func main() {
        var idle = IdleSharpness()
        precondition(!idle.activity(at: 0, input: false))
        precondition(idle.activity(at: 16, input: false))
        precondition(idle.activity(at: 200, input: true))
        precondition(!idle.consume(at: 449))
        precondition(idle.consume(at: 450))
        precondition(!idle.consume(at: 800))
        precondition(idle.activity(at: 900, input: true))
        precondition(!idle.consume(at: 1150))
        precondition(!idle.activity(at: 1600, input: false))
        precondition(idle.activity(at: 1900, input: true))
        precondition(idle.consume(at: 2150))

        precondition(idle.activity(at: 3000, input: true))
        idle.repaired(at: 3230)
        precondition(!idle.consume(at: 3250))
        precondition(!idle.consume(at: 3300))
        precondition(idle.activity(at: 3400, input: true))
        idle.repaired(at: 3625)
        precondition(idle.consume(at: 3650))

        let encoder = StereoOpus()!
        var desc = AudioStreamBasicDescription(mSampleRate: 48000, mFormatID: kAudioFormatOpus,
            mFormatFlags: 0, mBytesPerPacket: 0, mFramesPerPacket: 240, mBytesPerFrame: 0,
            mChannelsPerFrame: 2, mBitsPerChannel: 0, mReserved: 0)
        let format = AVAudioFormat(streamDescription: &desc)!
        let pcm = AVAudioFormat(standardFormatWithSampleRate: 48000, channels: 2)!
        let decoder = AVAudioConverter(from: format, to: pcm)!
        let compressed = AVAudioCompressedBuffer(format: format, packetCapacity: 1, maximumPacketSize: 1276)
        let output = AVAudioPCMBuffer(pcmFormat: pcm, frameCapacity: 240)!
        var count = 0, bytes = 0
        var channels = [[Float](), [Float]()]
        for i in 0..<48000 {
            let l = sin(Float(i) * 0.05) * 0.55
            let r = cos(Float(i) * 0.17) * 0.45
            precondition(encoder.append(l, r) { packet in
                count += 1
                bytes += packet.count
                packet.copyBytes(to: compressed.data.assumingMemoryBound(to: UInt8.self), count: packet.count)
                compressed.packetCount = 1
                compressed.byteLength = UInt32(packet.count)
                compressed.packetDescriptions![0] = AudioStreamPacketDescription(
                    mStartOffset: 0, mVariableFramesInPacket: 240, mDataByteSize: UInt32(packet.count))
                var sent = false
                var err: NSError?
                let status = decoder.convert(to: output, error: &err) { _, state in
                    if sent { state.pointee = .noDataNow; return nil }
                    sent = true
                    state.pointee = .haveData
                    return compressed
                }
                // AudioToolbox removes Opus lookahead from the first packet.
                precondition(status != .error && (1...240).contains(output.frameLength))
                if count > 1 { precondition(output.frameLength == 240) }
                for c in 0...1 {
                    channels[c] += Array(UnsafeBufferPointer(start: output.floatChannelData![c], count: Int(output.frameLength)))
                }
            })
        }
        precondition(count == 200)
        // Check both tones and channel separation independent of codec delay.
        func amplitude(_ samples: [Float], _ frequency: Double) -> Double {
            var x = 0.0, y = 0.0
            for i in 4800..<samples.count {
                x += Double(samples[i]) * cos(Double(i) * frequency)
                y += Double(samples[i]) * sin(Double(i) * frequency)
            }
            return 2 * hypot(x, y) / Double(samples.count - 4800)
        }
        for c in 0...1 {
            precondition(amplitude(channels[c], c == 0 ? 0.05 : 0.17) > 0.35)
            precondition(amplitude(channels[c], c == 0 ? 0.17 : 0.05) < 0.05)
        }
        print("Idle 250 ms OK, stereo Opus round trip OK, packets=\(count), payload=\(bytes * 8) bps")
    }
}
