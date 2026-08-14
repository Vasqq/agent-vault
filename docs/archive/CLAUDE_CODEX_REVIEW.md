Claude review opus 4.8-max:

```
AgentVault Requirements Audit (docs/REQUIREMENTS.md, 130 requirements)

Executive verdict

Rating: Not ready to drive architecture â but narrowly, and the gap is a localized cluster, not a rewrite.

Most of this document is genuinely strong: the settle path, the refusal-asymmetry enforcement point, the escape hatch, the front-run/double-settle handling, and the demo happy-path are specified at the right altitude and would survive contact with two independent engineers. But four defects sit exactly where an architect must commit structural decisions, and at those points the document forces a guess or encodes something that cannot be built as written: (1) the Vault/InstructionSender/TEE-machine topology is unspecified and collides with the framework's one-sender-per-extension constraint, so you cannot draw the component diagram; (2) the post-restart recovery model is self-contradictory â "policy re-delivery" is blocked by the very staleness rule meant to stop operator replay; (3) the marquee counter-reconstruction mechanism (ENC-16) mandates a settled/unsettled decomposition that the specified state (ENC-24) cannot support, so it is either impossible or silently double-counts; and (4) the settlement effects carry no ordering, opening a reentrancy double-spend on the native-C2FLR path that voids the "hard rails bound exposure even under compromise" claim. Fix those four and this is comfortably "Ready with fixes." A fifth blocker is environmental (the policy-write path currently reverts on Coston2) and is yours-to-escalate, not yours-to-reword.

I treated Section R and every prior "resolved" fork as unaudited and re-derived from scratch.

---
Strengths (specific, so the critique is trustworthy)

- Refusal asymmetry is enforced at the correct boundary. ENC-35 + SDK-07 rev.2 put the uniform-refusal collapse at the enclave wire, not in agent-controlled SDK code. That is the difference between a security property and a decoration, and Section R got it right.
- The front-run / double-settle vector is genuinely closed. Permissionless settle (VLT-17) + single-use nonce (VLT-23/24) + vendor idempotency generalized to any prior settlement to its own address (API-06 rev.2) + exactly-one re-present (SDK-12) compose into a coherent griefing defense. This is the most carefully reasoned corner of the document.
- Verification by extension-ID, not teeId (VLT-19/20) correctly survives the simulated-key rotation on every Docker restart (Â§24). Non-obvious, and exactly right.
- The escape hatch is specified as testable non-custody. VLT-09/11/14 + DASH-26's "construct chain transactions exclusively, no Enclave interaction" means a test can assert pause/withdraw work with the enclave process killed. That is the honest, verifiable form of the Â§14 claim.
- Vault-as-verifier (settle plays the role of transferWithAuthorization, signer â  from) delivers non-custody without depending on token-native EIP-3009, and the document correctly frames the resulting x402 incompatibility as the price of non-cus
- The schema's vaultAddress/chainId (rev.2) keep the multi-chain and multi-tenant roadmap open without foreclosure â the enclave can key by vault later.
- Section R caught real state-maintenance holes (VLT-34/35/36: operands that were tested but never        maintained). Those fixes are correct an
- Craft discipline is above average: EARS patterns applied consistently, rationale kept out of normative  clauses, a real defined-terms table, an
                                                                                                          ---
Blockers â fix before starting architecture                                                               
B1 â Vault multiplicity, InstructionSender identity, and TEE-machine count are unspecified, and collide with the framework                                                                                             
IDs: Glossary (Vault), VLT-06, VLT-01, DASH-01, ENC-18; against create-extension Â§"InstructionSender" and Â§24 step 4.
                                                                                                          The glossary makes the Vault also the Iits instruction-sending interface"), and VLT-06 has the Vault call sendInstructions (it forwards the instruction fee). But create-extension states the InstructionSender is "the only on-ct instructions," and Â§24 step 4 showsGetTeeExtensionInstructionsSender(483) resolving to a single contract. Therefore there can be exactly one   Vault per extension. Yet DASH-01 mandatÂ§12 beat 1 says "Owner creates vault" âactively implying repeatable, per-owner vault creation. One honest engineer builds a factory (many vaults); another hardcodes a pre-registered singleton. They cannot both be right, and the framework only permits the second. The same ambiguity extends to TeIds(id, 1) routes SET_POLICY to onerandom machine, while payment requests arrive over HTTPS (SDK-04) at some machine, and enclave state is per-process in-memory (Fork D) â coherent only if there is exactly one machine, which nothing states.

Why it blocks: you cannot draw the component diagram or the registration flow. Factory-vs-singleton, who     registers the InstructionSender, and hot are all undetermined.
                                                                                                             Fix: state explicitly that the MVP is a singleton Vault serving as the soleInstructionSender for a single-machine extension holding one Owner's policy; redefine "create vault"         (DASH-01, beat 1) as initialize the pre asset, deposit, Hard Rails, fee), notdeploy; and mark multi-vault/multi-tenancy explicitly as roadmap (Â§16.12), noting the schema's vaultAddress already reserves the seam.                                                                                  
B2 â Post-restart policy recovery is contradictory: "re-delivery" is blocked by ENC-32

IDs: ENC-31, ENC-32, ENC-16 rev.2 rationale, JOURNEY_PLAN Fork D, Â§16.10; interacts with DASH-11/12, Â§16.9. 
Fork D's resolved recovery model is "fail-closed + Owner re-delivery + chain rebuild." But ENC-32 refuses    any blob whose issuedAt is more than 15lock when no policy is active â which is precisely the post-restart state. A real policy composed hours or days ago therefore cannot be               re-delivered; its issuedAt is stale by the steady-state (strictly increasingissuedAt) and ENC-32 defends the restart window â both correct against operator replay â but the legitimate Owner's re-delivery and the operator's malicious replay are the same on-chain operation once the blob is >15 minutes old. The only escape is to recodAt via DASH-33, re-encrypted to therotated key via DASH-08). That requires the Dashboard to retain the policy plaintext and the credentialHash across sessions â which no requirement establishes, and DASH-11/12 forbid retaining the credential plaintext that would be needed to reconstruct it. Net effect: a restart can force a full credential re-issue and agent reconfiguration, not the advertised "re-delivery."                                                  
Why it blocks: the no-persistence design's entire recovery story â cited as resolved in three places â is not realizable from the requirements. Avery" builds something ENC-32 rejects.
                                                                                                             Fix: redefine recovery as recompose-witenabling requirements: (a) the Dashboard MUST persist the policy fields including credentialHash (never the credential plaintext) sufficient to       re-encrypt on demand, or (b) explicitlycredential re-issue and specify thatflow. Then reconcile the Fork D / ENC-16 language away from "re-delivery."
                                                                                                             B3 â ENC-16 mandates a settled/unsettle state cannot provide

IDs: ENC-16 (rev.3), ENC-24, ENC-33, ENC-34, ENC-27; VLT-30.

ENC-24 maintains the counters as running aggregates updated at issuance. ENC-16 requires, at policy-load,    recomputing "the settled portionâ¦ from etaining any in-memoryissued-but-unsettled contributions." That decomposition (counter = settled_from_chain + retained_unsettled)  is only computable if the enclave track it has settled â but ENC-24 specifies a single scalar and no requirement establishes a per-nonce ledger or any reconciliation of in-memory           contributions against settlement. Underation is ill-defined and resolves to one of: double-count (S + A, where the aggregate A already contains the now-settled items â budget silently over-restricts and eventually blocks legitimate spend), under-count (S alone, dropping unsettled â the agent oversubscribes by the unsettled amount)he intended behavior, never writtendown). Compounding it: the settled portion uses recomputation-time FTSO rate (ENC-34) while the retained portion uses issuance-time rate (ENC-24), so the two halves are on different rate bases by design.

Why it blocks: this is the mechanism the whole "restart is cosmetic, not a budget failure" argument (and
Fork C) rests on. As written it is the e implemented deterministically.

Fix: specify the state ENC-16 presumes e ledger keyed by nonce holding{usdValueAtIssuance, windowTimestamps}; at rebuild, cross-reference each in-memory nonce against VLT-30 settlement events (which already carry nonce), drop the settled ones from the retained set, and set counter
= Î£ chain-settled-in-window + Î£ retaineular by splitting the budget-window andrate-limit rebuilds, and state the mixed-rate-base consequence explicitly.

B4 â Settlement effects have no ordering; the native-C2FLR path is reentrant

IDs: VLT-24, VLT-29, VLT-33, VLT-34, VLement succeeds," unordered); Â§14two-layer-defense claim.

The settlement post-conditions are enumerated as an unordered set of same-transaction effects. For a
native-C2FLR vault, VLT-29 (transfer vato to via a value call. If to is acontract on the allowlist that reenters settle() with the same Authorization before VLT-24 records the nonce consumed, VLT-23 (nonce-not-consumed) passes again â double settle, bypassing VLT-26/27/34/35 accumulation
on the reentrant frame. Nothing mandate or a reentrancy guard. This is notcosmetic: it means the Hard Rails do not bound outflow, which directly falsifies Â§14's "contract-level public hard rails bound total exposure even under full enclave compromise" for the native asset.

Why it blocks: a custody contract whose stated safety property fails under a standard, well-known attack is
an architecturally wrong design, not anngineers will differ on whether toguard, and the consequence is fund loss.

Fix: add a requirement that all state effects (record nonce consumed, decrement balance, add day-total) execute before any external transfer, and that settle() is non-reentrant. Note the native-vs-ERC-20 distinction (see C6).

B5 â (Environmental) The sole policy-write path currently reverts on Coston2, and ENC-02 provides no fallback                                                                                                    
IDs: VLT-06, ENC-02; Â§24 step-4 log ("sendInstructionsâ¦ revert with 'only reward offers manager',"           unresolved [Q] since 07-17).
                                                                                                             Policy delivery has exactly one path byrite interface other than the FCCinstruction path"), and that path â sendInstructions â is currently reverting on Coston2 per your own validation log, which also blocks TEE-machine (re)registration. This stops demo beat 2, every policy update, and post-restart recovery. The requireme path works (they cite only theread-only registry proof from Â§24 step 4) and, because ENC-02 forbids any alternate policy ingress, offer no degraded mode.

Why it flags as a blocker: it is a live framework-impossibility for the demo, not a wording problem â but it is genuinely different in kind from B1ây out; you escalate to Flare (likelysigning-policy/reward-manager state, possibly STP.13-related) or wait it out.                               
Fix (two parts): (a) resolve the chain issue with Flare support before committing the architecture; (b)      surface the dependency in the requireme/risk on VLT-06 and ENC-02, and decidenow whether a sanctioned demo fallback exists (it does not today, by ENC-02 â that brittleness should be a conscious, documented choice).                                                                              
---
Fix-before-building-that-component

C1 â Hard Rails and fee parameters have no owner input, no source, and no unit discipline; the fee is        Owner-evadable
                                                                                                             IDs: VLT-25, VLT-31, VLT-18, DASH-01, D= atomic units).
VLT-25/31/18 require the Vault to record Owner-supplied Hard Rails, feeBps, fee recipient, and extension ID  "at initialization," but no DASH requirDASH-01 covers only asset selection,creation, and deposit. Units are unreconciled: Hard Rails are atomic (glossary) while DASH-02 mandates USD   display, with no conversion for input svior (a zero perSettlementMax bricks all settlements via VLT-26). Worse, if feeBps/recipient are Owner-set at init, the Owner can set the protocol fee to zero, defeating the day-one monetization thesis (Â§11/Â§19). Fix: add DASH requirements for Hard Rails  and (if Owner-set) fee inputs with expl and decide whether feeBps/recipient are set at deployment by the protocol (immutable, VLT-32) rather than at initialization by the Owner â the monetization thesis requires the former.

C2 â Rule evaluation order is undefined, and the demo's refusal beat sits on a double boundary              
IDs: ENC-03, ENC-14, ENC-37, API-08 rationale; Â§12 beat 5.                                                   At the demo's fourth call ($0.12 price,oth budget-window ($0.48 > $0.40) andrate-limit (4 > 3) fail simultaneously. ENC-14 logs "the identifier of the rule that fired" (singular) and   beat 5 shows the Owner "which rule firequirement orders evaluation. API-08'sown rationale asserts "refused on the budget window," presuming a priority that ENC-03/37 never establish. Two engineers report different rules; the owner-facing signal is nondeterministic on the exact beat you      demo. Fix: specify a deterministic evalprecedence) and state which singleReason Code/rule identifier ENC-14 records when multiple rules fail; align API-08's rationale to it.

C3 â FTSO feed identity and conversion are unspecified; C2FLR has no USD price                              
IDs: ENC-04, ENC-34, DASH-02/24.                                                                             ENC-04 reads "the latest FTSO block-latAsset's USD pair," but C2FLR isvalueless testnet gas with no market price (the pragmatic proxy is the Coston2 FLR/USD test feed), and it is unstated whether a USDT0/USD feed exist is simply treated as $1. No feed IDsare named, and the atomic-units-to-USD math (feed value + decimals + asset decimals + rounding direction) is
unspecified â rounding direction matterplementer cannot pick the feed. Fix:name both feed IDs (C2FLRâFLR/USD proxy, USDT0âfeed or fixed $1), specify the conversion arithmetic and rounding, and state the C2FLR-proxy assumption in the trust-model text.

C4 â The AgentâEnclave payment-request and EnclaveâSDK response are unspecified data shapes; the resource URL is dead

IDs: SDK-04, ENC-20, ENC-21, SDK-05.
The X-PAYMENT payload is x402-standard (good), but the inbound payment request (Payment Terms + resource URL
+ Credential) and the enclave's succession+signature the SDK base64-encodes)are custom interfaces with no schema â yet ENC-20 validates "schema" and SDK-04/05 marshal them. Separately, the resource URL is sent (SDK-04) but consumed by no ENC requirement (request-hash binding was removed in
Â§14; ENC-14 logs vendor+amount, not URL intended for owner-facing context thatis unspecified. Fix: define both wire schemas in the glossary/Section 4; either bind the resource URL to the blocked-attempts log context or drop it.

C5 â Authorization field population (to, value, units) and the vault-side EIP-712 domain are unstated

IDs: ENC-21/22/23/30, VLT-21, Glossary
ENC-30 sets from and the domain; ENC-22/23 set the window and nonce â but nothing sets to = payTo or value = the requested amount, the two fields that actually move money and that API-02/VLT-29 depend on. Critically, value is atomic units of the Settlement Asset (glossary) while policy evaluation is USD (ENC-04) â an implementer must be told the signed value is the vendor's atomic amount passed through, not the USD fAnd no VLT requirement mirrors ENC-30 ttruct the EIP-712 digest with its ownaddress as verifyingContract (the cross-vault replay defense is implied by the domain separator but nstated). Fix: add ENC requirements popuent Terms (atomic), and a VLTrequirement for the vault-side domain construction.                                                  
C6 â Dual-asset (native C2FLR vs ERC-20 USDT0) hides two implementations; native has no x402 accepts encoding

IDs: VLT-05/13/29/33, SDK-03, API-01; Glossary (Settlement Asset, Payment Terms).
"Transfer the Settlement Asset" and "ther two materially different code paths â native deposit is `pay

able (msg.value) while ERC-20 deposit ntive send hands control to the recipient (see B4) while ERC-20 transfer does not; reentrancy exposure differs. No requirement decomposes this. Worse, x402's accepts entry carries an asset token address (SDK-03 matches on it, API-01 emits it), but
native C2FLR is not a token â there is ddress? a wrapper?) for expressing ormatching a native-asset vault, so the "speaks the x402 wire format" claim is clean only for USDT0. Fix:
split the deposit/transfer requirementsdefine the native-asset accepts encoding or scope the x402-shaped demo to USDT0 and document C2FLR as the non-x402 path.

C7 â The simulated-TEE trust caveat is under-scoped; the glossary and Â§8.2 overclaim for the demo path

IDs: Glossary (Service Operator = "censSH-36/ENC-10, SDK-04; against north-star Â§8.2/Â§14.
The Section 2 caveat discloses that under simulated TEE the operator can observe monitoring data in transit. But that observation includes the policy summary itself (ENC-10 â DASH-36), which is the product's headline  secret (Â§8.2: "the operator cannot readhe payment path entirely: theCredential transits the same ngrok TLS (SDK-04), so the operator can capture it and spend within policy â    and, holding the simulated key, could fnly by Hard Rails. The glossary's flat"Service Operator | capability-bounded (censor only)" and Â§8.2's unqualified "operator cannot read policy"   are therefore false in the demo configuh star is honest about "simulated TEElocally" (Â§14); the requirements glossary is not. Fix: qualify the glossary and the Section-5.6 README       trust-model text: "censor only" holds u under simulated TEE the operatoradditionally can read the policy/credential in transit and forge authorizations â disclosed as a demo limitation. A judge will probe exactly this.                                                                
C8 â The framework-mandated GET /state is ungoverned, and the enclave's state is almost entirely sensitive
                                                                                                             IDs: none (gap); create-extension Â§"GETsitive data").
The framework requires GET /state. The enclave's natural state is policy, counters, and the credential digest â all sensitive. ENC-15 governs the custom read endpoint but nothing governs /state, so a naive state report leaks the secret policy. Fix: adGET /state report to non-sensitivestatus (e.g., policy version, quarantine flag, uptime) and explicitly excluding policy values, counters, and
the credential digest.

C9 â Vendor-retry outcomes are incomple

IDs: SDK-05/08/09/11, API-05/06.
The SDK handles vendor 200 (PAID), 402 re-present), and enclave timeout â butno requirement covers a vendor response that is neither 402 nor 200 (500, 5xx, malformed) on the retry, and there is no timeout for the vendor retry (maxTimeoutSeconds is parsed into Payment Terms but used nowhere). API-05 (return 402 on failure) and API-06 (serve on already-consumed nonce) have unspecified precedence â a vendor that returns API-05's 402 before checking API-06 forces the SDK-12 re-present to recover, which works
but should be intentional. Fix: define non-200 vendor responses and avendor-retry timeout; state API-06-before-API-05 precedence.

---
Opportunistic (fix when convenient)

- O1 â Non-singular mega-requirements.  2â4 capabilities; decompose.VLT-04/14/32 are negative-existence claims ("interface contains no function thatâ¦") â acceptable for a contract ABI but flag them as verify-by-inspection, not black-box test.                                     - O2 â Calendar-day Hard Rail permits ~ bucket by UTC day; under enclavecompromise an agent can spend dailyCeiling at 23:59 and again at 00:01. The Â§14 "bounds total exposure" claim should acknowledge the ~2Ã midnight effect or move to a rolling window.                               - O3 â Policy boundaries are learnable ich rule and value, but thePAID/DECLINED signal itself lets a prompt-injected agent binary-search thresholds (rate-limited to 3/hr and budget-costing, so bounded). Â§8.6/Â§14 should not imply boundaries are unlearnable â only that the policy    text is secret and cannot be exceeded.
- O4 â Resource-binding was removed. With request-hash gone (Â§14), a valid Authorization pays vendor+amount for anything the vendor chooses to servplicitly: vendor honesty rests on theallowlist + caps, not on resource binding.                                                              - O5 â DASH-15 threshold is arbitrary. SD (policy) and asset balance and is aweak low-balance signal; consider below-perSettlementMax or below-next-expected.
- O6 â "Read is harmless" (Section R decline) undersells the exposure. Reads return the headline-secret policy; the no-nonce conclusion is defeLS protects transit. Say so.
- O7 â Consumed-nonce storage is unbounded (VLT-23). Fine for the MVP; note it for production.
- O8 â STALE_REQUEST is read-path only. The payment path has no freshness bound (acceptable: replaying a payment request requires the Credential, which equals agent compromise). One line would prevent confusion.
- O9 â DASH-30 is should. It is the only cover for the â¤300 s post-revocation window where old
Authorizations still settle (ENC-22). G
- O10 â Owner always needs C2FLR gas even for a USDT0 vault (deposit, policy instruction fee,
pause/withdraw). Not a defect; worth a roadmap, which must abstract this.

---
I'll deliver the seven dedicated analyses next, then the final assessment
```

Codex review gpt 5.6-sol-max:
```
 Executive Verdict

  Rating: Not ready. The component boundaries and intended trust model are understandable, but the
  specification cannot yet drive correct architecture without material invention. The blocking defects are
  structural: the required enclave ingress is unsupported by the stated FCC framework, policy state is not
  bound to one current TEE, the claimed x402 v2 wire contract is wrong, rolling-counter semantics contradict
  themselves, restart recovery is incomplete, and the Vault requirements do not close all fund-moving paths.
  Section R improves the document but does not justify its final “Ready for implementation” claim.

  Strengths

  - VLT-08..15 and DASH-26 express the Owner escape hatch well: pause and withdrawal are chain-only and remain
    available while the Enclave is offline.

  - VLT-19..27 correctly separates attested authorization from public Hard Rails. VLT-23/24 give the
    settlement layer atomic nonce consumption.

  - ENC-24, ENC-26, and ENC-29 recognize concurrency and restart exposure rather than ignoring them.
  - ENC-35 places refusal asymmetry at the Enclave wire boundary. That is the correct enforcement point; SDK-
    07 alone would not have been sufficient.

  - VLT-16, VLT-27, VLT-30, and VLT-33..35 consistently treat the fee as additional outflow while preserving
    the Vendor’s quoted value.

  - The five prefixes are complete and sequential: 130 unique IDs with no duplicate or missing number.

  Blockers

  - B1: The Enclave ingress cannot be implemented as specified. ENC-10, ENC-28, ENC-29, and SDK-04 require two
    custom HTTPS endpoints in the custom-code layer. The framework permits app code to register action
    handlers only; infrastructure owns an HTTP server exposing exactly POST /action and GET /state, on
    localhost, with no custom-route registration API and no infrastructure modification (skills/create-
    extension/SKILL.md:95, skills/create-extension/references/base-spec.md:15). Fix: prove an externally
    reachable, attested ingress spike first, then specify route, TLS termination, proxy behavior, schemas,
    limits, and shared locking. If unsupported, one locked interface decision must change; ENC-28 cannot
    resolve the issue by assertion.

  - B2: A Vault is not bound to one current TEE state. VLT-06 does not identify a target machine, VLT-20
    accepts every production machine under the stored extension ID, and DASH-08/09 validates only PRODUCTION
    status. Each machine has separate volatile policy and counters; old simulated teeIds remain registered
    PRODUCTION after restart (AGENTVAULT_NORTH_STAR.md:329). A stale or parallel machine can therefore sign
    under an old policy or independent counters. Fix: pin exactly one teeId per MVP Vault; target policy
    instructions to it; require the recovered signer to equal it; and define Owner-only rotation while paused,
    followed by policy re-delivery and successful recovery before unpause.

  - B3: The x402 contract is neither v2 nor a defined custom scheme. SDK-02/05/09 and API-01..06 use
    body-carried terms and X-PAYMENT* headers. x402 v2 uses base64 PAYMENT-REQUIRED, PAYMENT-SIGNATURE, and
    PAYMENT-RESPONSE headers and CAIP-2 network identifiers (HTTP transport
    (https://github.com/x402-foundation/x402/blob/main/specs/transports-v2/http.md), v2 schema
    (https://github.com/x402-foundation/x402/blob/main/specs/x402-specification-v2.md)). More fundamentally,
    exact-EVM requires the signature to recover to authorization.from; AgentVault intentionally has TEE signer
    ≠ Vault from (exact-EVM scheme
    (https://github.com/x402-foundation/x402/blob/main/specs/schemes/exact/scheme_exact_evm.md)). Fix: pin a
    specific x402 version/commit and define a named AgentVault scheme profile containing the complete
    PaymentRequired, PaymentPayload, and SettlementResponse mappings, eip155:114, both asset encodings, and
    the custom verification/settlement algorithm. Do not label this payload exact.

  - B4: The cryptographic and registry verification contract is incomplete. The Authorization definition
    leaves EIP-712 version unset; no primary type string, digest construction, signature encoding, v
    convention, or signer-recovery input is specified. API-02 trusts any production TEE, while DASH-08/09 does
    not verify extension ID or instruction sender. Fix: normatively specify the complete EIP-712 domain and
    TransferWithAuthorization type hash, signature format, exact bytes passed to the TEE sign API, and
    Vault/API verification procedure (EIP-712 (https://eips.ethereum.org/EIPS/eip-712), ERC-3009
    (https://eips.ethereum.org/EIPS/eip-3009)). Every trust decision must check pinned teeId, PRODUCTION,
    expected extension ID, and getTeeExtensionInstructionsSender(extensionId) == Vault.

  - B5: The rolling-counter model is contradictory and incomplete. ENC-19 preserves counters unchanged on
    policy update, but ENC-16 recomputes them using the newly active window lengths. ENC-24/27 imply
    timestamped issuance records, yet no aging or eviction behavior is required. Restart reconstruction
    switches from issuance time/value to settlement time and current FTSO value (ENC-34), so a price movement
    or changed window changes historical spend. Fix: define the authoritative history model and exact interval
    boundaries. Preserve history records, not ambiguous scalar counters; derive both counters from those
    records; specify settlement transitions and expiry aging; and require restart reconstruction to produce
    the same result as uninterrupted execution, using historical price data or a cryptographically committed
    issuance value.

  - B6: The Service Operator is more capable than “censor only.” ENC-31/32 allows an old policy from the
    preceding 15 minutes to become active after restart, including a revoked Credential. ENC-04/16/34/36 trust
    unspecified RPC responses for prices, prior settlements, and pause state. The monitoring prose says a
    proxy may observe but not forge responses, yet no Enclave response signature or attested TLS channel
    exists. Fix: anchor a monotonically increasing policy sequence and ciphertext hash in the Vault; accept
    only the chain-current sequence after restart; reject materially future timestamps; pin and validate the
    RPC trust source or disclose it as trusted; and authenticate owner-read responses with the TEE key or
    terminate TLS inside the attested boundary.

  - B7: The Vault trust boundary is not closed. Nothing requires one-time initialization, prohibits upgrade/
    admin/delegatecall paths, or states that only settle and Owner withdrawal may transfer assets. VLT-24,
    VLT-34..36 require updates “within the same transaction” but not before external transfers, allowing a
    native-asset recipient or fee recipient to reenter before nonce/accounting effects. Daily-bucket rollover
    is also never maintained. Fix: require a non-upgradeable, single-initialization MVP Vault with no other
    outflow path; consume nonce and update accounting before any external transfer; revert the entire
    transaction if either transfer fails; apply equivalent ordering to withdrawal; and define the UTC bucket
    as floor(block.timestamp / 86400).

  - B8: Policy activation and restart recovery are not realizable end to end. The FCC lifecycle requires the
    caller to correlate and poll an asynchronous ActionResult, but no Dashboard requirement submits, polls,
    correlates, or handles failure. {NONE,PENDING,LIVE} cannot represent “old policy live, update pending.”
    After key rotation, the old ciphertext is undecryptable and the Dashboard is not required to retain any
    Owner-held recovery source. Fix: define active version and pending update as separate state; specify
    ActionResult correlation and every transition; define the source of /info or its replacement; and require
    either an Owner-held encrypted recovery artifact or an explicit recompose-and-reissue recovery flow.

  - B9: The binding demo has two simultaneous refusal causes. With three successful $0.12 calls, the fourth
    reaches $0.48 > $0.40 and is also payment four against maxPayments = 3. ENC-03 evaluates all rules, but
    ENC-14 records one rule; API-08 incorrectly says the fourth fails specifically on budget. Fix: change the
    binding fixture to either $0.40 plus 4/hour, or 3/hour plus at least $0.48; alternatively define and
    display all failed rules. Do not leave rule selection to evaluation order.

  Fix Before Building That Component

  - C1: Vault initialization and read interfaces are absent. VLT-01/03/18/25/31 require Owner, asset,
    extension, rails, and fee state, while DASH-01 only covers asset selection and deposit. Required getters
    for Dashboard, Enclave, SDK, and API are also unstated. Fix: publish the initialization tuple, validation
    constraints, immutable/mutable classification, and view ABI. Delete VLT-28 or fully specify Owner Hard
    Rails updates and their event.

  - C2: Monetary arithmetic is under-specified. ENC-04/34/37, API-08, and DASH-02/21/24 omit asset decimals,
    feed mapping, freshness, feed failure, integer precision, rounding, historical display conversion, and
    whether private budgets include protocol fees. Fix: add one monetary-calculation profile for C2FLR and
    USDT0, including fail-closed stale-feed behavior and conservative rounding.

  - C3: Direct interface schemas are missing. SDK-04, ENC-10/20/21/35, and the Owner Read Request definition
    do not specify HTTP methods, paths, field types, status codes, signature representation, or response
    envelopes. The SDK also has no configuration contract for Vault address, Enclave endpoint, network, or
    Credential. Fix: provide normative JSON Schemas/OpenAPI and the settle ABI after B1/B3 are resolved.

  - C4: Refusal logging is internally impossible for some inputs. ENC-14 requires vendor, USD amount, and a
    fired rule for every refusal, including malformed requests, bad credentials, no policy, quarantine, and
    pause. Multiple rules may fail. ENC-01/06/20/26 also sound as if their specific codes are returned on the
    payment wire, conflicting with ENC-35. Fix: log reasonCode, optional parsed fields, and failedRuleIds[];
    explicitly say specific codes are internal/owner-only and define one identical Agent-facing status/body.

  - C5: API idempotency creates free application replay. API-06 serves the resource whenever the nonce was
    previously consumed, so one payment can retrieve fresh data repeatedly. API-03/04/07 also do not ensure
    upstream data exists before settlement. Fix: bind the first presentation to a canonical request
    fingerprint, cache its exact response, and return only that cached response on duplicates; obtain and
    validate upstream data before settlement. Disclose that a malicious Vendor can still take payment and
    withhold service.

  - C6: The policy schema is illustrative, not normative. ENC-09/20 cannot be tested against the JSON sample:
    types, ranges, decimal precision, maximum lengths, address rules, unknown fields, and timestamp precision
    are undefined. DASH-33 does not populate ownerAddress, and the Enclave never checks metadata against Vault
    state. Fix: publish a closed JSON Schema with semantic constraints and require on-chain cross-checks for
    Owner, Vault, chain, asset, and policy sequence.

  - C7: Resource and chain-data bounds are missing. ENC-10/14 permits an unbounded in-memory log and unbounded
    owner-read response; an unauthenticated caller can fill it with invalid requests. ENC-16, DASH-16, and
    API-04/06 do not define canonical-log filtering, confirmation depth, or reorg handling. Fix: cap request
    sizes, use a bounded log with pagination, sanitize the framework GET /state, and define finality/reorg
    behavior.

  - C8: The SDK retry requirements directly conflict. SDK-11 requires returning SETTLEMENT_FAILED on a
    payment-bearing 402; SDK-12 requires retrying that same response once before returning. Matching also
    ignores scheme, and selection among multiple matches is undefined. Fix: specify a finite state machine:
    validate and deterministically select (version, scheme, network, asset), make one payment-bearing request,
    retry once only for the defined front-run/consumed-nonce response, then return one status.

  - C9: The simulated-TEE and policy-secrecy claims need narrowing. Simulated TEE is an acceptable MVP
    deployment choice, but it does not support the absolute §12 beat 7 claim that policy and key are private
    from the host. A flat decline also prevents direct disclosure, not behavioral inference through probing.
    Fix: retain the simulated path but explicitly scope confidentiality and attestation claims in the demo and
    trust-model text.

  - C10: Direct Flare registry coupling risks the roadmap. Coston2-specific assets and UI are acceptable MVP
    simplifications. Requiring the Vault itself to call Flare’s registry (VLT-19/20) is different: a Base EIP-
    1271 Vault cannot perform that lookup. Fix: specify the behavioral requirement as validation by an
    attested-signer verifier, with direct registry lookup as the Coston2 profile. Keep standard network/asset
    identifiers at SDK boundaries.

  Opportunistic

  - O1: Singularity violations recur. VLT-02, VLT-06, DASH-01, ENC-37, and API-02 each contain multiple
    independently testable obligations. Split them; numbering subchecks inside one clause does not restore
    singularity.

  - O2: Traceability claims are overstated. API-08 has no journey-node trace; §12 beat 7 has no requirement
    trace; journey nodes 5.5 and 5.6 have no reverse trace. Add the missing links after substantive fixes.

  - O3: Several clauses are unverifiable or mislabeled. Examples include “latest” in ENC-04, “payment
    completes” in SDK-09, “corresponding” in API-05, absolute random uniqueness in ENC-23, and ENC-34 labeled
    ubiquitous despite an event trigger. Pin external standards to versions or commits.

  Completeness & Gap Analysis

  Setup lacks a complete initialization contract and asynchronous policy activation. Monitoring lacks an
  implementable authenticated channel and restart-gap producer. Intervention has a strong pause/withdraw path
  but no defined Hard Rails-update behavior. Agent payment lacks a valid x402 profile and complete wire
  schema. Restart recovery lacks policy material, TEE rotation, and equivalent counter reconstruction.

  Consistency & Flow Trace

  The intended settle sequence is coherent at a high level, and fee operands now reconcile. It breaks at
  ingress, payload formation, signature interpretation, signer selection, atomic transfer ordering, and
  response parsing. Replay protection is good at authorization issuance/contract consumption, but incomplete
  for policy replay and resource replay. Section R genuinely improves I1, I2, I4, I5, I7, and I9; C1 remains
  unresolved, C2/C3 are partial, I3 changes semantics rather than preserving them, and I6 introduced the SDK-
  11/12 conflict.

  Architecture Readiness & Altitude

  A component diagram can be drawn. Deployable interface contracts cannot. An architect must invent enclave
  ingress, TLS and response authenticity, TEE selection/rotation, initialization and getter ABIs, four wire
  schemas, the x402 scheme, cryptographic byte encoding, the counter ledger, policy recovery, and finality
  rules. ENC-28 and VLT-06 also prescribe implementation placement/ABI before the required behavior is
  technically validated.

  Domain Soundness & Adversarial Results

  - Prompt-injected Agent: ENC-03/24/29/37 and VLT-26/27 bound requests in the intended single-instance case;
    B2, B5, and behavioral probing remain holes.

  - Malicious Service Operator: Owner exit survives via VLT-08..15; policy rollback, RPC manipulation, key
    substitution, and forged monitoring remain possible under B1/B2/B6.

  - Malicious Vendor: exact recipient/value and contract nonce prevent overcharge and payment replay;
    reentrancy, nondelivery, and reusable API proof remain open under B7/C5.

  - Griefing third party: expiry and nonce consumption stop stale/double settlement; permissionless front-
    running is recoverable in principle, but the current API/SDK retry contract is contradictory.

  Requirements-Craft Sample

  - VLT-06: split into “When the Owner submits a Policy Blob, the Vault shall send that blob in a VAULT/
    SET_POLICY instruction to the pinned TEE” and “The Vault shall forward the transaction’s instruction fee
    to the registry.”

  - ENC-37: create one requirement per rule, for example, “The maximum-per-payment check shall pass iff the
    conservatively rounded USD value is less than or equal to maxPerPayment.amount.”

  - DASH-01: split vault deployment, Settlement Asset selection, and deposit into separate requirements.
  - SDK-12: “If the first payment-bearing retry returns the defined consumed-nonce settlement failure, the SDK
    shall repeat the identical request once; if that retry fails, the SDK shall return SETTLEMENT_FAILED.”

  - API-02: separate signature/attestation, domain/Vault, terms, validity, nonce, asset/network, and
    simulation checks into individually testable requirements.

  Scope / Locked Decisions / Aspiration

  No requirement implements the five prohibited interfaces, and no material feature exceeds §11. The
  unavoidable Credential handoff should be declared an external deployment precondition, not turned into an
  Owner↔Agent requirement. The given-level tension is the binding absolute privacy line versus sanctioned
  simulated TEE; simulated deployment is not the defect, the unqualified claim is. Coston2 and dual-asset
  specialization are acceptable; direct registry coupling and nonstandard wire types are the roadmap risks.

  Traceability Spot-Check

  All 130 IDs exist exactly once and every requirement line has a Trace field. Journey nodes 1.1 through 5.4
  resolve, but 5.5 and 5.6 do not. Demo beats 1 through 6 have multiple traces; beat 7 has none. API-08 traces
  only a review note and demo beats, contrary to the document’s “every requirement names its journey node”
  rule.

  Final Assessment

  The document contains a strong product decomposition and several good security invariants, but its central
  interfaces and trust boundaries are not closed. The shortest path is to resolve B1 and B2 with working FCC
  spikes, define the custom x402/crypto profiles, then rewrite the counter, policy-version, Vault atomicity,
  and restart lifecycle requirements before architecture begins.

  Answer: No, this document is not ready to drive architecture or implementation now.
  ```