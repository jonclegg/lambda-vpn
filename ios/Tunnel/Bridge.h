#include <stdint.h>
void tunnelReady(uintptr_t identifier);
int tunnelWrite(uintptr_t identifier, void *packet, int length);
void tunnelEnded(uintptr_t identifier, const char *message);
void tunnelStart(uintptr_t identifier, void *profile, int length, const char *region);
void tunnelRead(uintptr_t identifier, void *packet, int length);
void tunnelStop(uintptr_t identifier);
