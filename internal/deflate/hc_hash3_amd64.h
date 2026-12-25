// Turns the hash3 parts of the searches and skips of hc_matchfinder_amd64.s
// on again after hc_nohash3_amd64.h.

#undef HC3LOAD
#undef HC3STORE
#undef HC3HASHA
#undef HC3HASHB
#undef HC3PREF
#undef HC3GATE
#define HC3ON
#define HC3LOAD HC3LOAD1
#define HC3STORE HC3STORE1
#define HC3HASHA HC3HASHA1
#define HC3HASHB HC3HASHB1
#define HC3PREF HC3PREF1
#define HC3GATE(ot) HC3GATE1(ot)
