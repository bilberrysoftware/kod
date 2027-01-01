# Welcome to kod

kod is the Kubernetes Offline Deployment tool.

kod makes it easy to take public 
[helm charts](https://helm.sh) 
and their container images and move them as a single archive
to a private registry for installation into an air-gapped Kubernetes instance. 
It also supports packaging and offline deployment of a single
[helmfile](https://helmfile.readthedocs.io/) definition, including ordered
installation of multiple Helm charts across namespaces, optional namespace
configuration and teardown.

![kod logo of a Haddock](images/logo.png)

## Getting Started

Please visit the [Installation Guide](install.md) then the [Quick Start Guide](quickstart.md) to get started!

## We're new!

This project was only started in April 2026, and so we're still working on our pre-launch quality releases.
Please be patient with us as we develop this new tool. Even better, 
[Raise an Issue or Request a feature](https://github.com/bilberrysoftware/kod/issues) 
on the kod Issues tracker. All feedback is welcome!
We aim to have a full v1.0.0 release as soon as possible. The tool can be evaluated already though using
our examples.

We evaluate our current 
[Technology Readiness Level (TRL)](https://www.ukri.org/councils/stfc/guidance-for-applicants/check-if-youre-eligible-for-funding/eligibility-of-technology-readiness-levels-trl/) 
as TRL3. This means we have a Proof of Concept level tool which has not been evaluated or used by outside
organisations yet. We have some external organisations now evaluating the tool and giving feedback, so this will
change soon. Below is a brief explanation of the TRL levels:-

[![TRL 3](./images/trl3.png)](./images/trl3.png)

Image adapted from “Eligibility of technology readiness levels”, retrieved 11 Apr 2026, on the UK RI website at 
[https://www.ukri.org/councils/stfc/guidance-for-applicants/check-if-youre-eligible-for-funding/eligibility-of-technology-readiness-levels-trl/](https://www.ukri.org/councils/stfc/guidance-for-applicants/check-if-youre-eligible-for-funding/eligibility-of-technology-readiness-levels-trl/) 

## Supporting open source

Bilberry Software Ltd are proud to support and develop kod as a tool for use for free by anyone in the Kubernetes
community. Specialist builds, support, and consulting are also available from 
[Bilberry Software Ltd.](https://www.bilberrysoftware.com/)

kod is an Apache-2.0 licensed software project. The documentation on this site is released under the CC-BY-4.0 license.

kod is Copyright 2026-2027 kod project contributors. The authors have asserted their moral rights.

