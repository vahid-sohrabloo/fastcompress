// Turns the hash3 parts of the searches and skips of hc_matchfinder_amd64.s
// off (the loops without hash3, hc_nohash3.go); hc_hash3_amd64.h turns them
// on again.

#undef HC3ON
#undef HC3LOAD
#undef HC3STORE
#undef HC3HASHA
#undef HC3HASHB
#undef HC3PREF
#undef HC3GATE
#define HC3LOAD
#define HC3STORE
#define HC3HASHA
#define HC3HASHB
#define HC3PREF
#define HC3GATE(ot)
