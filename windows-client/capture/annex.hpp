#pragma once
#include <cstdint>
#include <stdexcept>
#include <vector>

using Bytes = std::vector<uint8_t>;

// Media Foundation normally emits Annex B. Also accept four-byte lengths.
inline Bytes annex(const uint8_t* p, size_t size) {
    if (size >= 4 && !p[0] && !p[1] && (p[2] == 1 || (!p[2] && p[3] == 1)))
        return Bytes(p, p + size);
    Bytes result;
    while (size) {
        if (size < 4) throw std::runtime_error("short NAL length");
        size_t n = (uint32_t(p[0]) << 24) | (p[1] << 16) | (p[2] << 8) | p[3];
        p += 4;
        size -= 4;
        if (!n || n > size) throw std::runtime_error("invalid NAL length");
        result.insert(result.end(), {0, 0, 0, 1});
        result.insert(result.end(), p, p + n);
        p += n;
        size -= n;
    }
    return result;
}

struct ParameterSets {
    Bytes sps, pps;
    bool prepare(Bytes& au) {
        bool idr = false, hasSPS = false, hasPPS = false;
        size_t start = 0;
        auto save = [&](size_t end) {
            if (!start || start >= end) return;
            auto type = au[start] & 31;
            idr |= type == 5;
            if (type != 7 && type != 8) return;
            hasSPS |= type == 7;
            hasPPS |= type == 8;
            auto& dest = type == 7 ? sps : pps;
            dest = {0, 0, 0, 1};
            dest.insert(dest.end(), au.begin() + start, au.begin() + end);
        };
        for (size_t i = 2; i + 1 < au.size(); ++i) {
            if (au[i] != 1 || au[i-1] || au[i-2]) continue;
            save(i >= 3 && !au[i-3] ? i-3 : i-2);
            start = i + 1;
        }
        save(au.size());
        if (idr && (!hasSPS || !hasPPS)) {
            if (sps.empty() || pps.empty()) throw std::runtime_error("IDR without parameter sets");
            au.insert(au.begin(), pps.begin(), pps.end());
            au.insert(au.begin(), sps.begin(), sps.end());
        }
        return idr;
    }
};
