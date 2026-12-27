// Minimal OpenCL 1.2 ABI. Resolve only the functions used by the scaler so
// the executable keeps working on Linux hosts without an OpenCL loader.
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

// At most 16 workers. Each queue may retain at most 500 MB of buffers.
enum { scaler_slots = 16, slot_budget = 500000000 };
typedef struct {
    void *queue, *horizontal, *vertical;
    void *buffers[3];
    size_t sizes[3];
} scaler_slot;

typedef struct {
    void *lib, *device, *context, *program;
    scaler_slot slots[scaler_slots];
    int (*GetPlatformIDs)(unsigned, void **, unsigned *);
    int (*GetDeviceIDs)(void *, uint64_t, unsigned, void **, unsigned *);
    int (*GetDeviceInfo)(void *, unsigned, size_t, void *, size_t *);
    void *(*CreateContext)(const intptr_t *, unsigned, void **, void (*)(const char*,const void*,size_t,void*),void*,int*);
    void *(*CreateCommandQueue)(void *,void *,uint64_t,int *);
    void *(*CreateProgramWithSource)(void *,unsigned,const char **,const size_t *,int *);
    int (*BuildProgram)(void *,unsigned,void **,const char *,void (*)(void *,void *),void *);
    void *(*CreateKernel)(void *,const char *,int *);
    void *(*CreateBuffer)(void *,uint64_t,size_t,void *,int *);
    int (*SetKernelArg)(void *,unsigned,size_t,const void *);
    int (*EnqueueNDRangeKernel)(void *,void *,unsigned,const size_t *,const size_t *,const size_t *,unsigned,void **,void **);
    int (*EnqueueWriteBuffer)(void *,void *,unsigned,size_t,size_t,const void *,unsigned,void **,void **);
    int (*EnqueueReadBuffer)(void *,void *,unsigned,size_t,size_t,void *,unsigned,void **,void **);
    int (*ReleaseMemObject)(void *);
    int (*ReleaseKernel)(void *);
    int (*ReleaseProgram)(void *);
    int (*ReleaseCommandQueue)(void *);
    int (*ReleaseContext)(void *);
    char name[256];
} scaler;

static void scaler_close(scaler *s) {
    if (!s) return;
    for (int i=0; i<scaler_slots; i++) {
        scaler_slot *q=&s->slots[i];
        for (int j=0; j<3; j++)
            if (q->buffers[j]) s->ReleaseMemObject(q->buffers[j]);
        if (q->vertical) s->ReleaseKernel(q->vertical);
        if (q->horizontal) s->ReleaseKernel(q->horizontal);
        if (q->queue) s->ReleaseCommandQueue(q->queue);
    }
    if (s->program) s->ReleaseProgram(s->program);
    if (s->context) s->ReleaseContext(s->context);
    if (s->lib) dlclose(s->lib);
    free(s);
}

static scaler *scaler_open(const char *source) {
    scaler *s = calloc(1,sizeof(scaler));
    if (!s) return NULL;
    s->lib = dlopen("libOpenCL.so.1", RTLD_NOW|RTLD_LOCAL);
    if (!s->lib) goto fail;
#define LOAD(f) if (!(s->f = dlsym(s->lib,"cl" #f))) goto fail
    LOAD(GetPlatformIDs); LOAD(GetDeviceIDs); LOAD(GetDeviceInfo);
    LOAD(CreateContext); LOAD(CreateCommandQueue); LOAD(CreateProgramWithSource);
    LOAD(BuildProgram); LOAD(CreateKernel); LOAD(CreateBuffer); LOAD(SetKernelArg);
    LOAD(EnqueueNDRangeKernel); LOAD(EnqueueWriteBuffer); LOAD(EnqueueReadBuffer); LOAD(ReleaseMemObject);
    LOAD(ReleaseKernel); LOAD(ReleaseProgram); LOAD(ReleaseCommandQueue); LOAD(ReleaseContext);
#undef LOAD
    void *platforms[16];
    unsigned n = 0;
    if (s->GetPlatformIDs(16,platforms,&n)) goto fail;
    for (unsigned i=0; i<n && i<16; i++) {
        void *dev;
        // CL_DEVICE_TYPE_GPU only. Prefer NVIDIA over an integrated adapter.
        if (s->GetDeviceIDs(platforms[i],4,1,&dev,NULL)) continue;
        unsigned vendor=0;
        s->GetDeviceInfo(dev,0x1001,sizeof(vendor),&vendor,NULL);
        if (!s->device || vendor==0x10de) s->device=dev;
        if (vendor==0x10de) break;
    }
    if (!s->device) goto fail;
    s->GetDeviceInfo(s->device,0x102b,sizeof(s->name)-1,s->name,NULL);
    s->context=s->CreateContext(NULL,1,&s->device,NULL,NULL,NULL);
    if (!s->context) goto fail;
    s->program=s->CreateProgramWithSource(s->context,1,&source,NULL,NULL);
    if (!s->program || s->BuildProgram(s->program,1,&s->device,NULL,NULL,NULL)) goto fail;
    return s;
fail:
    scaler_close(s);
    return NULL;
}

static int scaler_pass(scaler *s,scaler_slot *q,void *k,void *in,void *out,int from,int to,int w,int h) {
    size_t dims[] = {(size_t)w,(size_t)h};
    return s->SetKernelArg(k,0,sizeof(in),&in) || s->SetKernelArg(k,1,sizeof(out),&out)
        || s->SetKernelArg(k,2,sizeof(from),&from) || s->SetKernelArg(k,3,sizeof(to),&to)
        || s->EnqueueNDRangeKernel(q->queue,k,2,NULL,dims,NULL,0,NULL,NULL);
}

// A caller owns its slot until the blocking read completes. Kernel arguments
// are mutable, so only the program and context are shared between queues.
static int scaler_run(scaler *s,int slot,void *src,void *dst,int sw,int sh,int dw,int dh) {
    scaler_slot *q=&s->slots[slot];
    if (!q->queue) {
        q->queue=s->CreateCommandQueue(s->context,s->device,0,NULL);
        q->horizontal=s->CreateKernel(s->program,"horizontal",NULL);
        q->vertical=s->CreateKernel(s->program,"vertical",NULL);
        if (!q->queue || !q->horizontal || !q->vertical) return 0;
    }
    size_t need[3]={(size_t)sw*sh*4,(size_t)dw*sh*16,(size_t)dw*dh*4};
    size_t total=0;
    for (int i=0; i<3; i++)
        total+=need[i]>q->sizes[i] ? need[i] : q->sizes[i];
    if (total>slot_budget) return 0;
    const unsigned flags[3]={4,1,2};
    for (int i=0; i<3; i++) {
        if (q->sizes[i]>=need[i]) continue;
        if (q->buffers[i]) s->ReleaseMemObject(q->buffers[i]);
        q->buffers[i]=s->CreateBuffer(s->context,flags[i],need[i],NULL,NULL);
        q->sizes[i]=q->buffers[i] ? need[i] : 0;
        if (!q->buffers[i]) return 0;
    }
    void **b=q->buffers;
    // Blocking copies keep Go pointers valid. Other queues can run concurrently.
    return !s->EnqueueWriteBuffer(q->queue,b[0],1,0,need[0],src,0,NULL,NULL)
        && !scaler_pass(s,q,q->horizontal,b[0],b[1],sw,dw,dw,sh)
        && !scaler_pass(s,q,q->vertical,b[1],b[2],sh,dh,dw,dh)
        && !s->EnqueueReadBuffer(q->queue,b[2],1,0,need[2],dst,0,NULL,NULL);
}
