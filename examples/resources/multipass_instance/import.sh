#!/bin/bash

# Import an existing Multipass instance
tofu import multipass_instance.example existing-instance-name

# Multipass does not report launch-time settings (image, cloud_init, cloud_init_content,
# bridged, networks). The first apply after import records them in state with a warning
# instead of replacing the instance, so make sure they match the existing instance.
