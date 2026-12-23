---
title: Stacks and deploys
description: What a stack is, your first deploy in five steps, and where to read about branches, outages, checks and the rest.
sidebar:
  order: 6
---

A stack is one repository's containers: a compose file, or a Dockerfile as a stack of one. With neither, Nexul can [build it anyway](/docs/guide/creating-stacks/#without-a-dockerfile). You deploy it, roll it back and delete it as a whole, and it runs in Docker on one of your machines.

## Your first deploy

1. Have a machine to run it on. `nexul install` put a [runner](/docs/guide/runners/) on your server, so you can use that one straight away.
2. Press **New project** in the sidebar and pick the repository. In a project you already have, choose **New service** in its **Settings → Services**.
3. Nexul reads the repository, finds its compose file or Dockerfile and proposes the service. Pick the machine and fill in its environment values.
4. Give it a hostname if it should be on the internet, or skip that for now, and deploy.
5. Follow the deploy on the stack's page. When **Last deploy** says **Succeeded**, it is up. If it failed, its log says why: fix that and press **Retry**.

To ship again, press **Deploy** at the top right of the stack's page, or add a [branch rule](/docs/guide/branch-deploys/) and every push deploys it. To take it down, see [Delete a stack](/docs/guide/creating-stacks/#deleting-a-stack).

## Where to read on

- **[Create and set up a stack](/docs/guide/creating-stacks/)**: where a stack comes from, its variables, who may touch it, and how to remove it. <a id="creating-a-stack"></a><a id="three-ways-to-create-a-stack"></a><a id="the-new-stack-wizard-step-by-step"></a>[Create one](/docs/guide/creating-stacks/#creating-a-stack), <a id="from-a-template"></a>[from a template](/docs/guide/creating-stacks/#from-a-template), [without a Dockerfile](/docs/guide/creating-stacks/#without-a-dockerfile), <a id="the-stack-page"></a><a id="containers"></a>[the stack page](/docs/guide/creating-stacks/#the-stack-page), <a id="environment"></a>[environment](/docs/guide/creating-stacks/#environment), <a id="who-can-see-and-deploy-a-stack"></a>[who can see and deploy it](/docs/guide/creating-stacks/#who-can-see-and-deploy-a-stack), <a id="which-machines-a-stack-can-use"></a>[which machines it can use](/docs/guide/creating-stacks/#which-machines-a-stack-can-use), <a id="deleting-a-stack"></a>[delete one](/docs/guide/creating-stacks/#deleting-a-stack).
- **[Deploy and roll back](/docs/guide/deploying/)**: ship, cancel, retry and go back. <a id="deploying"></a><a id="deploying-one-action-per-stack-shape"></a><a id="next-steps"></a>[Deploy](/docs/guide/deploying/#deploying), <a id="retrying-a-failed-deploy"></a>[retry a failed deploy](/docs/guide/deploying/#retrying-a-failed-deploy), <a id="deploys-without-downtime"></a>[deploys without downtime](/docs/guide/deploying/#deploys-without-downtime), <a id="build-on-another-machine"></a>[build on another machine](/docs/guide/deploying/#build-on-another-machine).
- **[Branch deploys and previews](/docs/guide/branch-deploys/)**: deploy on every push, and give each branch a copy of its own. <a id="branch-deploys"></a>[Add a rule](/docs/guide/branch-deploys/#add-a-rule), <a id="what-a-copy-starts"></a>[what a copy starts](/docs/guide/branch-deploys/#what-a-copy-starts), <a id="let-idle-copies-sleep"></a>[let idle copies sleep](/docs/guide/branch-deploys/#let-idle-copies-sleep), <a id="when-a-copy-goes-away"></a>[when a copy goes away](/docs/guide/branch-deploys/#when-a-copy-goes-away).
- **[Stacks in a file](/docs/guide/stacks-file/)**: keep a project's stacks in its repository and review changes as a diff. <a id="keeping-stacks-in-a-file"></a>[Turn it on](/docs/guide/stacks-file/#turn-it-on).
- **[Scheduled jobs](/docs/guide/stack-jobs/)**: run a command on a schedule in a container. <a id="jobs"></a>[Add a job](/docs/guide/stack-jobs/#add-a-job).
- **[Vulnerabilities](/docs/guide/vulnerabilities/)**: known vulnerabilities in the images a stack runs. [Turn scans on](/docs/guide/vulnerabilities/#turn-it-on), [fix them](/docs/guide/vulnerabilities/#fix-them), [accept one](/docs/guide/vulnerabilities/#accept-one-you-can-live-with).
- **[Watch a stack](/docs/guide/stack-health/)**: logs, load, errors and checks from outside. <a id="logs"></a>[Logs](/docs/guide/stack-health/#logs), <a id="requests"></a>[requests](/docs/guide/stack-health/#requests), <a id="resources"></a>[CPU and memory](/docs/guide/stack-health/#resources), <a id="error-rate"></a>[error rate](/docs/guide/stack-health/#error-rate), <a id="checks"></a>[checks](/docs/guide/stack-health/#checks), <a id="when-a-machines-disk-fills"></a>[when a disk fills](/docs/guide/stack-health/#when-a-machines-disk-fills).
- **[Outages and on call](/docs/guide/outages/)**: who hears about a crash, and what each outage leaves behind. <a id="when-a-service-goes-down"></a>[When a service goes down](/docs/guide/outages/#when-a-service-goes-down), <a id="watching-a-stack"></a>[watching a stack](/docs/guide/outages/#watching-a-stack), <a id="crash-tickets"></a>[crash tickets](/docs/guide/outages/#crash-tickets), <a id="crash-notices"></a>[crash notices](/docs/guide/outages/#crash-notices), <a id="on-call"></a>[on call](/docs/guide/outages/#on-call), <a id="the-episode-page"></a>[the episode page](/docs/guide/outages/#the-episode-page), <a id="retrospective"></a>[retrospective](/docs/guide/outages/#retrospective), <a id="draft-the-narrative"></a>[draft the narrative](/docs/guide/outages/#draft-the-narrative), <a id="runbooks"></a>[runbooks](/docs/guide/outages/#runbooks).
- **[Catalog and owners](/docs/guide/stack-catalog/)**: every stack in one table, its owner and its score. <a id="catalog-and-scorecards"></a>[Catalog and scorecards](/docs/guide/stack-catalog/#catalog-and-scorecards), <a id="ownership"></a>[ownership](/docs/guide/stack-catalog/#ownership), <a id="campaigns"></a>[campaigns](/docs/guide/stack-catalog/#campaigns).
