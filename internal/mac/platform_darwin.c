#include <SystemConfiguration/SystemConfiguration.h>
#include <errno.h>
#include <net/if.h>
#include <net/if_utun.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/kern_control.h>
#include <sys/sys_domain.h>
#include <unistd.h>

int connectTunnel(int descriptor, char *name) {
    struct ctl_info info = { .ctl_name = UTUN_CONTROL_NAME };
    if (ioctl(descriptor, CTLIOCGINFO, &info) < 0) return -1;
    struct sockaddr_ctl address = {
        .sc_len = sizeof(address),
        .sc_family = AF_SYSTEM,
        .ss_sysaddr = AF_SYS_CONTROL,
        .sc_id = info.ctl_id
    };
    if (connect(descriptor, (struct sockaddr *)&address, sizeof(address)) < 0) return -1;
    socklen_t length = IFNAMSIZ;
    return getsockopt(descriptor, SYSPROTO_CONTROL, UTUN_OPT_IFNAME, name, &length);
}

// configd removes this resolver even if launchd kills the daemon.
SCDynamicStoreRef addResolver(const char *name) {
    SCDynamicStoreRef store = SCDynamicStoreCreate(NULL, CFSTR("Stealthbox VPN"), NULL, NULL);
    if (!store) return NULL;
    int priority = 1;
    CFNumberRef order = CFNumberCreate(NULL, kCFNumberIntType, &priority);
    const void *keys[] = { kSCPropNetDNSServerAddresses,
        kSCPropNetDNSSupplementalMatchDomains, kSCPropNetDNSSupplementalMatchOrders, kSCPropInterfaceName };
    const void *items[] = { CFSTR("1.1.1.1"), CFSTR(""), order };
    const void *values[4];
    values[3] = CFStringCreateWithCString(NULL, name, kCFStringEncodingUTF8);
    for (int i = 0; i < 3; i++)
        values[i] = CFArrayCreate(NULL, &items[i], 1, &kCFTypeArrayCallBacks);
    CFDictionaryRef settings = CFDictionaryCreate(NULL, keys, values, 4,
        &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    Boolean success = SCDynamicStoreAddTemporaryValue(store,
        CFSTR("State:/Network/Service/StealthboxVPN/DNS"), settings);
    CFRelease(settings);
    for (int i = 0; i < 4; i++) CFRelease(values[i]);
    CFRelease(order);
    if (!success) {
        CFRelease(store);
        return NULL;
    }
    return store;
}
