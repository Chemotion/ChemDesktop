//go:build darwin && cgo

#import <Cocoa/Cocoa.h>

extern void goHandleMacOSURL(const char *rawURL);

@interface ChemURLEventHandler : NSObject
- (void)handleGetURLEvent:(NSAppleEventDescriptor *)event
           withReplyEvent:(NSAppleEventDescriptor *)replyEvent;
@end

@implementation ChemURLEventHandler
- (void)handleGetURLEvent:(NSAppleEventDescriptor *)event
           withReplyEvent:(NSAppleEventDescriptor *)replyEvent {
  (void)replyEvent;
  NSAppleEventDescriptor *directObj = [event paramDescriptorForKeyword:keyDirectObject];
  NSString *urlString = [directObj stringValue];
  if (urlString != nil && [urlString length] > 0) {
    const char *utf8 = [urlString UTF8String];
    if (utf8 != NULL) {
      goHandleMacOSURL(utf8);
    }
  }
}
@end

static ChemURLEventHandler *chemURLHandler = nil;

void registerMacOSURLHandler(void) {
  @autoreleasepool {
    if (chemURLHandler == nil) {
      chemURLHandler = [[ChemURLEventHandler alloc] init];
      [[NSAppleEventManager sharedAppleEventManager]
          setEventHandler:chemURLHandler
              andSelector:@selector(handleGetURLEvent:withReplyEvent:)
            forEventClass:kInternetEventClass
               andEventID:kAEGetURL];
    }
  }
}
