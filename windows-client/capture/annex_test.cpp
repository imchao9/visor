#include "annex.hpp"
#include <cassert>
int main() {
    ParameterSets sets;
    Bytes params{0,0,0,1,0x67,10,0,0,1,0x68,11};
    assert(!sets.prepare(params));
    Bytes avcc{0,0,0,2,0x65,20};
    auto key = annex(avcc.data(),avcc.size());
    assert(sets.prepare(key));
    assert(key == Bytes({0,0,0,1,0x67,10,0,0,0,1,0x68,11,0,0,0,1,0x65,20}));
    Bytes delta{0,0,1,0x41,0};
    assert(!sets.prepare(delta));
    assert(annex(delta.data(),delta.size())==delta);
    try { annex(avcc.data(),avcc.size()-1); return 1; }
    catch (const std::runtime_error&) {}
    return 0;
}
