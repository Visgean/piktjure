// Separable Catmull-Rom with scale-dependent support for antialiasing.
inline float weight(float x) {
    x = fabs(x);
    if (x >= 2.0f) return 0.0f;
    if (x < 1.0f) return (1.5f*x - 2.5f)*x*x + 1.0f;
    return ((-0.5f*x + 2.5f)*x - 4.0f)*x + 2.0f;
}

kernel void horizontal(global const uchar4 *src, global float4 *tmp, int sw, int dw) {
    int x = get_global_id(0), y = get_global_id(1);
    float scale = (float)sw/dw, center = (x + .5f)*scale - .5f;
    int first = max(0, (int)floor(center - 2*scale));
    int end = min(sw, (int)ceil(center + 2*scale));
    float4 color = 0;
    float sum = 0;
    for (int i = first; i < end; i++) {
        float w = weight((center-i)/scale);
        color += convert_float4(src[y*sw+i])*w;
        sum += w;
    }
    tmp[y*dw+x] = color/sum;
}

kernel void vertical(global const float4 *tmp, global uchar4 *dst, int sh, int dh) {
    int x = get_global_id(0), y = get_global_id(1), dw = get_global_size(0);
    float scale = (float)sh/dh, center = (y + .5f)*scale - .5f;
    int first = max(0, (int)floor(center - 2*scale));
    int end = min(sh, (int)ceil(center + 2*scale));
    float4 color = 0;
    float sum = 0;
    for (int i = first; i < end; i++) {
        float w = weight((center-i)/scale);
        color += tmp[i*dw+x]*w;
        sum += w;
    }
    color /= sum;
    color.xyz = min(color.xyz, (float3)(color.w));
    dst[y*dw+x] = convert_uchar4_sat_rte(color);
}
