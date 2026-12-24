FROM scratch
COPY --chmod=0555 bin/yabuki /yabuki
ENTRYPOINT ["/yabuki"]
