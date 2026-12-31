// Host harness for the audio path of DS5Dongle 3c43774. Real WDL and packetizer,
// simulated USB, FIFO, clock and radio. The microphone is off. A placeholder
// for Opus becomes ready as soon as a speaker input block is available.
#include <algorithm>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <cstdio>
#include <cstdlib>
#include <string>
#include <deque>
#include <vector>
#include "resample.h"
#define __not_in_flash_func(name) name
#define DISABLE_SPEAKER_PROC 0
#define ENABLE_DEBUG 0
struct Config_body {
    int mic_select=3, speaker_select=3, audio_buffer_length=32, packet_mode=1, polling_rate_mode=0;
    float haptics_gain=1.f;
} cfg;
const Config_body& get_config(){return cfg;}
bool busy_state_stream=false;
bool bt_frequent_state_reports(uint64_t){return busy_state_stream;}
uint8_t reportSeqCounter=0,packetCounter=0;
uint32_t tick=0;
uint64_t time_us_64(){return 1000000ull+tick*1000ull;}
struct queue_t{
    size_t size=0,cap=0;
    std::deque<std::vector<uint8_t>> q;
};
void queue_init(queue_t *q,size_t size,size_t cap){q->size=size;q->cap=cap;}
bool queue_is_full(queue_t *q){return q->q.size()==q->cap;}
size_t queue_get_level(queue_t *q){return q->q.size();}
bool queue_try_add(queue_t *q,const void* src){
    if(queue_is_full(q))return false;
    auto p=static_cast<const uint8_t*>(src);
    q->q.emplace_back(p,p+q->size); return true;
}
bool queue_try_remove(queue_t *q,void*dst){
    if(q->q.empty())return false;
    if(dst)memcpy(dst,q->q.front().data(),q->size);
    q->q.pop_front(); return true;
}
bool available=false;
int16_t frame[48*4];
size_t frame_bytes=sizeof frame;
bool tud_audio_available(){return available;}
size_t tud_audio_read(void*dst,size_t n){
    assert(n==sizeof frame && frame_bytes<=n && available);
    memcpy(dst,frame,frame_bytes); available=false; return frame_bytes;
}
#ifndef TEST_HID_TX
bool bt_write(const uint8_t *, uint16_t);
bool bt_write_audio(const uint8_t *p, uint16_t n, uint64_t) { return bt_write(p, n); }
void bt_cancel_audio() {}
#endif
struct tu_fifo_t{};
tu_fifo_t* tud_audio_get_ep_in_ff(){std::abort();}
int tu_fifo_count(tu_fifo_t*){std::abort();}
int tud_audio_get_ep_in_fifo_threshold(){std::abort();}
int tu_fifo_remaining(tu_fifo_t*){std::abort();}
void tud_audio_write(void*,int){std::abort();}
bool mic_elastic_read(int16_t*,int){std::abort();}
void mic_elastic_write(int16_t*,int){std::abort();}
void core1_entry(){}
void multicore_launch_core1_with_stack(void(*)(),uint32_t*,size_t){}
void update_mic_status();
#ifndef TRANSITION_TEST
bool bt_write(const uint8_t *p,uint16_t n){
    fwrite(&tick,4,1,stdout);fwrite(&n,2,1,stdout);
    fwrite(p,1,n,stdout);return true;
}
#include "audio.inc"
// Also compile against the historical, untagged audio queues.
template<class PCM, class Opus>
void tag(PCM const& pcm, Opus& opus){
    if constexpr(requires { opus.block=pcm.block; }) opus.block=pcm.block;
}
int main(int argc,char **argv){
    assert(argc==4);
    cfg.haptics_gain=std::stof(argv[1]);
    cfg.packet_mode=std::atoi(argv[2]);
    cfg.speaker_select=std::atoi(argv[3]);
    audio_init();
    while(fread(frame,sizeof(frame),1,stdin)==1){
        ++tick; available=true;
        audio_loop();
        audio_raw_element pcm{};
        if(queue_try_remove(&audio_fifo,&pcm)){
            audio_spk_element dummy{};
            tag(pcm,dummy);
            const bool ok=queue_try_add(&audio_spk_fifo,&dummy);
            assert(ok);
        }
        audio_loop(); // pump the queue before the next USB tick
    }
}
#endif
