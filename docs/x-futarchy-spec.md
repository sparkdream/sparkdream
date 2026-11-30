# Technical Specification: `x/futarchy`

## 1. Abstract

The `x/futarchy` module implements an on-chain prediction market system using the Logarithmic Market Scoring Rule (LMSR) automated market maker. It is the accountability engine of the Spark Dream chain: prediction markets are used as confidence-vote instruments that elastically extend or shorten council tenure based on market sentiment, with no oracle dependency.

Key principles:
- **LMSR pricing**: a constant-function automated market maker with the cost function `C(qY, qN) = b * ln(e^(qY/b) + e^(qN/b))`, where `b` is a liquidity parameter derived from the creator's seed liquidity.
- **Trust-gated creation**: only ESTABLISHED+ members (verified via `x/rep`) can open markets, so prediction markets are not a vector for spam or grief by drive-by accounts.
- **Two-tier authorization**: governance-only parameters (`min_liquidity`, `default_min_tick`, `max_lmsr_exponent`) require a full `MsgUpdateParams` proposal, while operational parameters (`trading_fee_bps`, `max_duration`, `max_redemption_delay`) can be tuned by the Commons Council Operations Committee.
- **No oracle dependency**: market resolution is deterministic, derived from the share pools at `end_block`. No external data feed is needed and no human resolver is consulted.
- **Gas-metered math**: every iteration of the `Exp` and `Ln` series approximations consumes gas, so unbounded numerical work cannot starve consensus.
- **Hooks for elastic tenure**: when integrated with `x/commons`, market resolution drives council term extension (+20%), term slashing (-50%), or no change (invalid).
- **Fair settlement on cancellation**: cancelled and `RESOLVED_INVALID` markets snapshot a settlement price so existing share holders can redeem instead of having their funds trapped: the LMSR-implied price of the pools for a cancelled market, the time-weighted price for an invalid one.

---

## 2. Dependencies

| Module | Purpose |
|--------|---------|
| `x/auth` | Address codec, module account resolution |
| `x/bank` | Liquidity transfers, conditional token mint/burn, fee payouts to `fee_collector` |
| `x/rep` | Trust-level gating (`GetTrustLevel`) for `MsgCreateMarket`. Wired post-depinject via `SetRepKeeper` |
| `x/commons` | *(optional)* Committee/council policy authorization (`IsCouncilOrCommitteePolicy`) for operational parameter updates. Wired post-depinject via `SetCommonsKeeper`. Falls back to gov-authority-only when not wired. Programmatic market creation (`CreateMarketInternal`) is initiated by the Commons keeper for confidence-vote markets, and the Commons keeper registers as a `FutarchyHooks` consumer to apply elastic tenure on resolution |

---

## 3. State Objects

### 3.1. Market

The single state object describing a prediction market and its full LMSR state.

```protobuf
message Market {
  // Metadata
  uint64 index = 1;
  string creator = 2;
  string symbol = 3;
  string question = 4;

  // Configuration
  string denom = 5;
  string min_tick = 6;        // cosmossdk.io/math.Int

  // Temporal properties
  int64 end_block = 7;
  int64 redemption_blocks = 8;
  int64 resolution_height = 9;
  string status = 10;

  // LMSR state
  string b_value = 11;        // cosmossdk.io/math.LegacyDec
  string pool_yes = 12;       // cosmossdk.io/math.Int
  string pool_no = 13;        // cosmossdk.io/math.Int

  // Liquidity tracking
  string initial_liquidity = 14;     // cosmossdk.io/math.Int
  string liquidity_withdrawn = 15;   // cosmossdk.io/math.Int

  // Settlement price for CANCELLED and RESOLVED_INVALID markets that have
  // outstanding shares. Empty for ACTIVE or RESOLVED_YES/NO markets.
  string settlement_price_yes = 16;  // cosmossdk.io/math.LegacyDec

  // Time-weighted price (Section 7.4): sum over blocks of the YES price in
  // effect, the height accumulated up to, and the market's creation height.
  string twap_accumulator = 17;      // cosmossdk.io/math.LegacyDec
  int64 twap_last_height = 18;
  int64 start_height = 19;

  // For Confidence Vote markets created by x/commons: the policy address of the
  // target council whose members are blocked from self-trading.
  string target_group_policy = 20;

  // Cumulative gross trade volume (uspark) across all MsgTrade calls.
  string total_volume = 21;          // cosmossdk.io/math.Int

  // Snapshotted at market creation from params.twap_warmup_bps and
  // params.min_resolution_volume (start_height and 0 for pre-upgrade markets).
  int64 twap_start_height = 22;
  string min_resolution_volume = 23; // cosmossdk.io/math.Int
}
```

Status values are stored as plain strings (no proto enum):

| Status | Meaning |
|--------|---------|
| `ACTIVE` | Market is open. Trades can be submitted. |
| `RESOLVED_YES` | The time-weighted YES price over the market's life was above 1/2 (Section 7.4). Yes shares pay 1:1. |
| `RESOLVED_NO` | The time-weighted YES price was below 1/2. No shares pay 1:1. |
| `RESOLVED_INVALID` | Nobody traded, the market's volume stayed under its `min_resolution_volume`, or the time-weighted price was exactly 1/2. Outstanding shares (if any) redeem at the time-weighted price (Section 7.2). |
| `CANCELLED` | Governance terminated the market via `MsgCancelMarket`. Outstanding shares redeem at the LMSR-implied price snapshot. |

### 3.2. Params

Full parameter set, controlled by governance (`x/gov` authority).

```protobuf
message Params {
  string min_liquidity = 1;        // cosmossdk.io/math.Int
  int64 max_duration = 2;          // blocks
  string default_min_tick = 3;     // cosmossdk.io/math.Int
  int64 max_redemption_delay = 4;  // blocks
  uint64 trading_fee_bps = 5;      // basis points
  string max_lmsr_exponent = 6;    // numerical-stability ceiling for exp/ln
  string min_resolution_volume = 7; // cosmossdk.io/math.Int; markets below this resolve INVALID
  uint64 twap_warmup_bps = 8;      // basis points of market duration excluded from TWAP (max 5000)
}
```

### 3.3. FutarchyOperationalParams

The subset of `Params` that the Commons Council Operations Committee can update via `MsgUpdateOperationalParams` (no full governance proposal required). Governance-only fields (`min_liquidity`, `default_min_tick`, `max_lmsr_exponent`) are excluded.

```protobuf
message FutarchyOperationalParams {
  uint64 trading_fee_bps = 1;
  int64 max_duration = 2;
  int64 max_redemption_delay = 3;
}
```

### 3.4. Conditional Tokens (Bank Denom)

Trades mint outcome shares as bank-native tokens with the denom format:

```
f/{market_id}/{outcome}    // outcome ∈ {"yes", "no"}
```

Example: market 1 yes shares are denominated `f/1/yes`. Holders custody and transfer these like any other bank coin and burn them on redemption.

---

## 4. Storage Schema

Using the Cosmos SDK collections framework:

| Collection | Key | Value | Purpose |
|------------|-----|-------|---------|
| `Params` | (singleton) | `Params` | Module parameters |
| `Market` | `uint64` (market id) | `Market` | Primary market record |
| `MarketSeq` | (singleton sequence) | `uint64` | Auto-incrementing market id |
| `ActiveMarkets` | `(int64 end_block, uint64 market_id)` pair | (key-only set) | Index of unresolved markets, ordered by `end_block` so the EndBlocker can walk only the prefix that has expired |

---

## 5. Messages

### 5.1. CreateMarket

Open a new prediction market. The creator deposits SPARK as initial liquidity; this seeds the LMSR `b` parameter.

```protobuf
message MsgCreateMarket {
  string creator = 1;
  string symbol = 2;
  string initial_liquidity = 3;  // cosmossdk.io/math.Int
  string question = 4;
  int64 end_block = 5;
}
```

**Validation:**
- `creator` must be a member with trust level `TRUST_LEVEL_ESTABLISHED` or higher (`x/rep.GetTrustLevel`). Fails closed if the rep keeper is not wired.
- `initial_liquidity` is non-nil, non-negative, and at least `min_liquidity`.
- `end_block - current_block` is positive and does not exceed `max_duration`.
- The resulting `sdk.Coin` (denom `uspark`, amount = `initial_liquidity`) is valid.

**Logic:**
1. Verify trust level via `x/rep`.
2. Compute `duration = end_block - current_block`; reject non-positive values with `ErrInvalidDuration`.
3. Pull `initial_liquidity` SPARK from the creator into the `futarchy` module account.
4. Compute `b_value = initial_liquidity / ln(2)` so the maximum subsidy loss equals `initial_liquidity`.
5. Allocate a fresh market id from `MarketSeq`.
6. Initialize `Market` with `pool_yes = pool_no = 0`, `min_tick = default_min_tick`, `liquidity_withdrawn = 0`, `status = ACTIVE`.
7. Persist the `Market` and add `(end_block, market_id)` to `ActiveMarkets`.
8. Emit `market_created` event.

`MsgCreateMarket` always uses zero `redemption_blocks` (Liquid Markets pattern). Programmatic creation via `CreateMarketInternal` (used by `x/commons`) supports a non-zero redemption delay.

### 5.2. Trade

Buy yes or no shares against an active market.

```protobuf
message MsgTrade {
  string creator = 1;
  uint64 market_id = 2;
  bool is_yes = 3;
  string amount_in = 4;  // cosmossdk.io/math.Int (collateral spent)
  string min_shares_out = 5;  // optional slippage bound; empty/0 = none
}
```

**Validation:**
- Market exists and `status == ACTIVE`.
- `current_block < end_block`: trading closes at `end_block` (the market resolves at the end of that block).
- If `market.target_group_policy` is set (Confidence Vote market), `creator` must not be a member of that target council (`ErrCouncilMemberCannotTrade`).
- `amount_in` is non-nil, non-negative, denomination matches `market.denom`.
- `amount_in >= market.min_tick` (spam protection).

**Logic:**
1. Compute `fee = amount_in * trading_fee_bps / 10000` (truncated). Reject if the post-fee remainder is zero or negative.
2. Accumulate the time-weighted price: `twap_accumulator += p_yes(pool_yes, pool_no) * (current_block - twap_last_height)`, then `twap_last_height = current_block`. This runs before the pools move, so the price left by the last trade of a block counts for the following blocks.
3. Compute `currentCost = C(pool_yes, pool_no)` and `newCost = currentCost + (amount_in - fee)`.
3. Solve for the new winning pool using a numerically-stable rearrangement of the LMSR:
   ```
   newPool_target = newCost + b * ln(1 - exp((pool_loser - newCost) / b))
   shares_out = newPool_target - pool_target
   ```
   Reject the trade with "would deplete market liquidity" if the inner term `1 - exp(...)` is non-positive.
   Reject it if `|pool_yes' - pool_no'| / b > max_lmsr_exponent` (the price bound, Section 12.2) or if `shares_out < min_shares_out`.
4. Send `amount_in` SPARK from the trader to the futarchy module account. Forward `fee` to the standard `fee_collector` module.
5. Mint `shares_out` of `f/{market_id}/{outcome}` and transfer to the trader.
6. Persist the updated `Market` and emit `market_trade`.
7. Return `MsgTradeResponse{ shares_out }`.

Truncation note: `shares_out` is truncated to `Int`; trades that round to zero shares are rejected.

### 5.3. Redeem

Claim collateral after a market resolves.

```protobuf
message MsgRedeem {
  string creator = 1;
  uint64 market_id = 2;
}
```

**Validation:**
- Market is in a redeemable status (`RESOLVED_YES`, `RESOLVED_NO`, `CANCELLED`, `RESOLVED_INVALID`).
- If `redemption_blocks > 0`, then `current_block >= resolution_height + redemption_blocks`.
- The redeemer holds at least one outstanding share for this market.

**Logic:**

Two payout regimes:

- **Winning path** (`RESOLVED_YES` or `RESOLVED_NO`): the holder's full balance of the winning denom (`f/{id}/{winner}`) is burned and they receive an equal amount of `market.denom` 1:1. Any losing shares the holder still carries are burned in the same redemption (they are worth nothing and would otherwise sit in the wallet as dust); the `redeem` event's `shares_burned` lists both.
- **Settled path** (`CANCELLED` or `RESOLVED_INVALID` with non-zero pools): both yes and no balances are burned and the holder receives `yes_balance * settlement_price_yes + no_balance * (1 - settlement_price_yes)`. The settlement price was snapshotted at resolution / cancellation time (Section 7.2: the pools' LMSR price for `CANCELLED`, the time-weighted price for `RESOLVED_INVALID`). Truncation losses are absorbed silently (dust loss is accepted).

If both pools were zero at resolution (`RESOLVED_INVALID` with no trades), no shares were ever minted and there is nothing to redeem; the creator's entire subsidy is returned automatically at resolution.

Every redemption emits `market_redeemed`. A redeem with no shares fails with `ErrInsufficientFunds` (standard Cosmos convention: a no-op is an error, so batch clients should check balances first).

### 5.4. WithdrawLiquidity

Allow the market creator to recover any LMSR residual not yet paid. The EndBlocker already returns the residual automatically at resolution (Section 7.4), so this message only matters when that automatic refund failed (it is logged and left for this message). With nothing owed it fails with `ErrInvalidRequest` ("No liquidity available to withdraw"), a deliberate no-op error.

```protobuf
message MsgWithdrawLiquidity {
  string creator = 1;
  uint64 market_id = 2;
}
```

**Validation:**
- Sender is the original `market.creator`.
- Market is in `RESOLVED_YES`, `RESOLVED_NO`, or `RESOLVED_INVALID` (cancellation refunds inside `MsgCancelMarket` itself).
- Computed residual exceeds `liquidity_withdrawn` (otherwise nothing is owed).

**Logic:**
1. Compute the LMSR creator residual via `computeCreatorResidual` (see Section 7.3).
2. Pay `residual - liquidity_withdrawn` SPARK to the creator and bump `liquidity_withdrawn`.
3. Emit `liquidity_withdrawn` event.

### 5.5. CancelMarket

Emergency governance termination of an active market.

```protobuf
message MsgCancelMarket {
  string authority = 1;   // x/gov authority
  uint64 market_id = 2;
  string reason = 3;
}
```

**Authorization:** must equal the `x/gov` authority address.

**Logic:**
1. Verify authority and that the market is `ACTIVE`.
2. Set `status = CANCELLED`, `resolution_height = current_block`, and remove the market from `ActiveMarkets`.
3. If any trades happened (`pool_yes > 0` or `pool_no > 0`), snapshot the LMSR-implied YES price into `settlement_price_yes` so holders can redeem at a fair price.
4. Compute and refund the creator's residual minus `liquidity_withdrawn`.
5. Persist the market and emit `market_cancelled`.

Like EndBlocker resolution, cancellation settles the creator immediately.

### 5.6. UpdateParams

Full governance parameter update.

```protobuf
message MsgUpdateParams {
  string authority = 1;  // x/gov authority
  Params params = 2;
}
```

**Authorization:** must equal the `x/gov` authority. Returns `ErrInvalidSigner` otherwise.

### 5.7. UpdateOperationalParams

Operations Committee tuning of the operational subset.

```protobuf
message MsgUpdateOperationalParams {
  string authority = 1;
  FutarchyOperationalParams operational_params = 2;
}
```

**Authorization:** governance authority, Commons Council policy address, or the Commons Operations Committee policy address (an executed committee proposal), verified via `x/commons.IsCouncilOrCommitteePolicy(addr, "commons", "operations")`. An individual committee member is not enough: a market-wide fee is a committee decision. Falls back to gov-authority-only if `x/commons` is not wired. `trading_fee_bps` is capped by the compiled ceiling `MaxTradingFeeBps = 500` (5%) in `Params.Validate`, so even a committee decision cannot stop trading with a 100% fee.

**Logic:**
1. Verify authorization.
2. Validate `operational_params` standalone.
3. Merge with current params (`ApplyOperationalParams` overwrites `trading_fee_bps`, `max_duration`, `max_redemption_delay` and preserves the governance-only fields).
4. Re-validate the merged params and persist.

---

## 6. Queries

| Query | Input | Output | Description |
|-------|-------|--------|-------------|
| `Params` | (none) | `Params` | Current module parameters |
| `GetMarket` | `index` (market id) | `Market` | Single market by id |
| `ListMarket` | pagination | `[]Market` | All markets (paginated) |
| `GetMarketPrice` | `market_id`, `is_yes`, `amount` | `price`, `shares_out` | Quote for a hypothetical trade without mutating state. Deducts `trading_fee_bps` from `amount` before the LMSR math exactly as `MsgTrade` does, so `shares_out` matches what the trade delivers; `price` is quoted against the gross amount |

---

## 7. Business Logic

### 7.1. LMSR Pricing

The cost function and price are:

```
C(qY, qN) = b * ln(e^(qY/b) + e^(qN/b))
p_yes(qY, qN) = exp(qY/b) / (exp(qY/b) + exp(qN/b))
```

The implementation in `types/lmsr.go` is numerically stabilized:
- `Exp` uses range reduction: the argument is halved `k` times until `|r| <= 1`, the Maclaurin series is summed on `r`, and the result is squared `k` times. `Ln` writes `x = m * 2^k` with `m` in `[1, 2)` and sums the atanh series on `m` (`|y| <= 1/3`), adding `k * ln 2` with `ln 2` at full 18-decimal precision. Both stop at the last representable LegacyDec digit (`Epsilon = 1e-18`) with a 100-iteration cap, and are accurate for any argument (the plain series used before diverged: `Exp(-60)` evaluated to `-4.4e19`).
- `Exp` and `Ln` consume `LmsrIterationGasCost = 200` gas per iteration via the SDK gas meter (`lmsr_exp_iteration` / `lmsr_ln_iteration`). This bounds worst-case work and lets the standard gas mechanism pay for arithmetic.
- Nothing is clamped. `C` is computed as `b * (max + ln(1 + e^(min-max)))`, the price as a logistic of `(qY - qN)/b`, and `ln(1 + e^z)` as `z + ln(1 + e^-z)` for `z > 0`, so no `Exp` argument is ever positive. The old absolute clamp flattened the cost function past `max_lmsr_exponent * b` and produced negative shares, forced overpayment and a wrong settlement price (FUT-03).
- `max_lmsr_exponent` is a **price bound**, not a clamp: a trade that would leave `|qY - qN| / b > max_lmsr_exponent` is rejected. It is capped by the compiled ceiling `MaxLmsrExponentCeiling = 30`. Because it no longer enters the cost, settlement or residual math, changing it never reprices open markets.
- `b = initial_liquidity / ln 2` uses the 18-decimal `ln 2`, so `C(0, 0) = b ln 2` equals the subsidy to rounding.

`Ln(x)` is undefined for `x <= 0` and returns an error rather than panicking; trade computation surfaces this as `ErrInvalidRequest` with "trade too large: would deplete market liquidity".

### 7.2. Settlement Price Snapshot

A market that ends without a winner stores a settlement price in `Market.SettlementPriceYes`; `Redeem` pays YES shares at it and NO shares at one minus it, so no funds are trapped.

**Cancelled market (non-zero pools).** The cancel handler stores the LMSR price of the pools:

```
SettlementPriceYes(b, qY, qN) = exp(qY/b) / (exp(qY/b) + exp(qN/b))
```

**`RESOLVED_INVALID` market (non-zero pools).** The EndBlocker stores the time-weighted YES price the market was decided on (Section 7.4), clamped to `[0, 1]`:

```
settlement_price_yes = twap_accumulator / (end_block - twap_start_height)
```

It does not use the price of the final pools. An LMSR buyer pays the average price along the curve while the final pool price is the marginal one, so redeeming at the pool price returned more than the trade cost, taken from the creator's residual. A market that was certain to end INVALID (under its volume floor, or untraded) therefore paid a guaranteed profit to whoever traded in its last block: about 2.6 SPARK for a 90 SPARK trade on an untraded 1,000 SPARK market, growing roughly with the square of the trade. In the time-weighted price that trade weighs one block of the window, and it redeems for less than it cost whenever the window is two blocks or longer. To come out ahead a trader has to hold the price for more than about half of the window, exposed to every other trader for that time, which is the property the YES/NO outcome already rests on.

Only a market without TWAP fields (none is created by this binary) still settles an INVALID resolution at the pool price. The outcome rule itself is unchanged, so a market open across the upgrade resolves YES, NO or INVALID exactly as before; the one difference is the price an INVALID market with outstanding shares redeems at.

### 7.3. Creator Residual

The creator's correct withdrawal amount depends on the resolution regime (`x/futarchy/keeper/settlement.go::computeCreatorResidual`):

| Regime | Formula | Notes |
|--------|---------|-------|
| `RESOLVED_YES` / `RESOLVED_NO` | `C(q) - q_winner = b * ln(1 + exp((q_loser - q_winner) / b))` | Winners are paid 1:1 from the module account; the residual is the leftover collateral. Capped at `initial_liquidity` when the winner holds at least as many shares as the loser. Under time-weighted resolution the winner can hold fewer shares; the residual then exceeds the subsidy (the losing traders paid for it) and is still fully backed, since the module holds `C(q)` for the market. |
| `CANCELLED`, or `RESOLVED_INVALID` settled at the pools' own price (non-zero pools) | `b * H(p_yes)` where `H(p) = -p ln(p) - (1-p) ln(1-p)` | Equal to entropy of the implied distribution scaled by `b`. Equivalent to `C(qY, qN) - qY * p_yes - qN * p_no`. |
| `RESOLVED_INVALID` settled at the time-weighted price (non-zero pools) | `C(qY, qN) - qY * p - qN * (1 - p)`, `p = settlement_price_yes` | The module holds `C(q)` for the market and `C(q) >= max(qY, qN)`, so the residual is never negative and residual plus redemptions never exceeds what the market holds. Not capped at `initial_liquidity`: traders who bought above the settlement price paid for the difference. `computeCreatorResidual` takes this branch whenever the stored settlement price differs from the pools' own price. |
| `CANCELLED` / `RESOLVED_INVALID` (zero pools) | `initial_liquidity` | No trades, full subsidy refund. |
| Other statuses | error | Withdrawal not allowed. |

Where the math bounds the residual by `initial_liquidity` (settled regime, and a winner with at least as many shares) it is capped there against rounding.

### 7.4. EndBlocker (Resolution Loop)

Each block, `EndBlocker` (`keeper.ResolveExpiredMarkets`) walks `ActiveMarkets` over the prefix `[*, current_height]`, taking at most `MaxResolutionsPerBlock = 100` markets; the rest stay indexed and resolve in the following blocks, oldest first. Each market resolves in its own `CacheContext`. The EndBlocker never returns an error: a failing market is logged and retried next block, because an EndBlock error is a consensus failure that would halt the chain.

1. Load the `Market`. If missing or non-`ACTIVE`, drop the index entry (orphan cleanup).
2. Resolve on the **time-weighted price** (FUT-01), with warmup and minimum volume gates:
   - If the market's snapshotted `min_resolution_volume > 0` and `market.total_volume` is below it -> `RESOLVED_INVALID` (dust markets cannot move council tenure). The time-weighted price is still computed: it is the settlement price.
   - Warmup window: `warmup_end = start_height + (end_block - start_height) * twap_warmup_bps / 10000`. Blocks prior to `warmup_end` do not accrue to `twap_accumulator`, preventing Block-1 TWAP squatting before other traders react.
   - Finish the accumulator up to `end_block` and take `twap = twap_accumulator / (end_block - warmup_end)`:
   - no trades (both pools zero) -> `RESOLVED_INVALID`
   - `twap > 1/2` -> `RESOLVED_YES`
   - `twap < 1/2` -> `RESOLVED_NO`
   - `twap == 1/2` -> `RESOLVED_INVALID`
3. Set `resolution_height = current_height`.
4. For `RESOLVED_INVALID` with non-zero pools, snapshot `settlement_price_yes` = the time-weighted price of step 2 (Section 7.2), never the LMSR price of the final pools.
5. Persist the market, remove it from `ActiveMarkets`, emit `market_resolved`.
6. Return the creator's residual (Section 7.3) minus `liquidity_withdrawn` to `market.creator` and emit `liquidity_withdrawn` with `automatic=true` (FUT-02). Programmatic creators such as the x/commons module account never sign `MsgWithdrawLiquidity`, so their residual used to stay in the module account forever. The refund runs in its own `CacheContext`; a failure is logged and leaves the residual for `MsgWithdrawLiquidity`.
7. Call `Hooks.AfterMarketResolved(market_id, winner)` with `"yes"`, `"no"` or `"invalid"` (FUT-07: listeners need the INVALID call to clean up their link to the market). The hook runs in its own `CacheContext`; an error is logged and its writes are discarded.

**Why time-weighted (design decision, FUT-01).** Resolving on the final pool comparison let whoever traded last flip the outcome: near parity, `s` shares of the trailing side cost less than `s`, so the last trader in the end block (in practice the block proposer) decided the market and profited with certainty, and for x/commons confidence markets decided council tenure. The chosen design is the conservative one: trading closes at `end_block`, and the outcome is the time-weighted average of the LMSR price over the whole window. A last-minute trade moves the average by at most `blocks_left / duration`, and holding the price away from fair for long enough to matter costs real money against every other trader. Payouts stay winner-takes-1:1 and remain solvent whichever side wins, because the module holds `C(q) >= max(q_yes, q_no)` for each market. Alternatives considered: a trading freeze alone (the last trader before the freeze still decides), or the price at a random height (needs a randomness source). **Decided (kept):** a market resolves on its time-weighted YES price and trades in the end block are rejected. A futarchy market therefore expresses the averaged belief over its life rather than the closing belief, for confidence votes and user markets alike.

### 7.5. Hooks

The module exposes a `FutarchyHooks` interface so other modules can react to market resolution:

```go
type FutarchyHooks interface {
    AfterMarketResolved(ctx context.Context, marketId uint64, winner string) error
}
```

`winner` is `"yes"`, `"no"` or `"invalid"`; the hook fires for every resolution, including `RESOLVED_INVALID`, so a consumer can drop its link to the market. `MultiFutarchyHooks` composes multiple hook subscribers. The hook is registered via the keeper's `SetHooks` method (single-set; subsequent calls panic).

### 7.6. Confidence-Vote Integration with `x/commons`

When integrated with `x/commons`, the futarchy module is the engine of elastic council tenure (`x/commons/keeper/governance_logic.go` and `hooks.go`):

- At 50% of a council's term, `x/commons.TriggerGovernanceMarket` programmatically calls `CreateMarketInternal` (bypassing the public `MsgCreateMarket` and its trust-level gate) with:
  - `symbol = "CONF-{group}-{height}"`, `question = "Confidence Vote: {group}"`
  - `duration = 72000` blocks (~5 days at 6s blocks)
  - `redemption_blocks = 302400` (~21 days)
  - `subsidy = 1000 SPARK` paid by the commons module account
- The created `market_id` is recorded in `MarketToGroup` so the resolution hook can find the linked council. `MarketToGroup` holds only live markets (the hook drops the link on every outcome), so it doubles as the "is a confidence market of this group still open" check.
- A trigger that fires while the group's market is still open (futarchy was turned off and back on during the market, FUT-201) opens **no second market**: two concurrent markets would both resolve, both move the term and each cost a subsidy. The trigger emits `confidence_market_skipped` (`group`, `reason=market_already_open`) and only reschedules the next trigger, so the loop continues from the live market.
- On `AfterMarketResolved`:
  - `winner = "yes"` (high confidence) -> council's `current_term_expiration` extended by `term_duration / 5` (+20%), capped at two terms from `current_time`.
  - `winner = "no"` (low confidence) -> `current_term_expiration` reduced by `term_duration / 2` (-50%), floored at `current_time` so it never expires in the past.
  - `winner = "invalid"` (`RESOLVED_INVALID`) -> no tenure change; emits `market_invalid_no_quorum`.
- The 1,000 SPARK subsidy's residual returns to the commons module account automatically at resolution (Section 7.4).
- Resolution is time-weighted (Section 7.4), so the last trader before `end_block` cannot decide council tenure.

### 7.7. Genesis

`InitGenesis` re-imports every market exactly as exported, then rebuilds the `ActiveMarkets` index for any market still in `ACTIVE` so the EndBlocker can pick it up after import. `MarketSeq` is seeded to `max(imported_index) + 1` so freshly-created markets cannot collide with imported ids. `ExportGenesis` walks the full `Market` collection and emits the params snapshot.

---

## 8. Default Parameters

| Parameter | Default | Rationale |
|-----------|---------|-----------|
| `min_liquidity` | 100,000 (`uspark`) | Minimum subsidy a creator must commit, prevents zero-`b` markets |
| `max_duration` | 5,256,000 blocks (~1 year at 6s) | Upper bound on how long collateral can sit in a market |
| `default_min_tick` | 1,000 (`uspark`) | Per-trade minimum, spam protection |
| `max_redemption_delay` | 5,256,000 blocks (~1 year) | Upper bound on the post-resolution lock |
| `trading_fee_bps` | 30 (0.3%) | Sent to `fee_collector`; the standard validator fee path. Compiled ceiling 500 (5%) |
| `max_lmsr_exponent` | "20" | Price bound: trades may not push `|q_yes - q_no| / b` past it. Compiled ceiling 30 |
| `min_resolution_volume` | 100,000,000 (`100 SPARK`; `0` in testparams) | Minimum cumulative `total_volume` required for YES/NO resolution; below resolves `RESOLVED_INVALID`. Compiled ceiling `MaxMinResolutionVolume` = 100,000,000,000 (100,000 SPARK). The floor is one absolute amount for markets of every size, so the ceiling is absolute too (1,000 times the default, 100 times a confidence market's subsidy): a floor no market reaches would resolve every market INVALID |
| `twap_warmup_bps` | 1000 (10%; `0` in testparams) | Initial fraction of market duration excluded from TWAP accumulation (max 5000 = 50%) |

Confidence-vote markets created by `x/commons` use a 1000 SPARK subsidy, ~5-day duration, and ~21-day redemption delay (constants in `x/commons/keeper/governance_logic.go`).

---

## 9. Error Codes

| Error | Code | Description |
|-------|------|-------------|
| `ErrInvalidSigner` | 1100 | Authority mismatch on `MsgUpdateParams` / `MsgUpdateOperationalParams` |
| `ErrInvalidDuration` | 1101 | `end_block <= current_block` on market creation |

The module also returns standard `cosmos-sdk/types/errors` for input-shape problems (`ErrInvalidRequest`, `ErrUnauthorized`, `ErrInvalidAddress`, `ErrInvalidCoins`, `ErrNotFound`, `ErrInsufficientFunds`).

---

## 10. Events

| Event | Attributes | Trigger |
|-------|------------|---------|
| `market_created` | `market_id`, `creator`, `symbol`, `liquidity` | `CreateMarketInternal` (called by `MsgCreateMarket` and by `x/commons`) |
| `market_resolved` | `market_id`, `end_block`, `outcome`, `twap_accumulator` | EndBlocker resolution |
| `market_trade` | `market_id`, `trader`, `outcome`, `amount_in`, `fee`, `shares_out`, `pool_yes`, `pool_no` | `MsgTrade` |
| `market_redeemed` | `market_id`, `redeemer`, `shares_burned`, `payout` | `MsgRedeem` |
| `market_cancelled` | `market_id`, `reason`, `refunded` | `MsgCancelMarket` |
| `liquidity_withdrawn` | `market_id`, `creator`, `amount` (+ `automatic=true` from the EndBlocker) | `MsgWithdrawLiquidity`, automatic residual refund at resolution |
| `elastic_tenure` | `group`, `action` (extended/shortened), `seconds` | Resolution hook in `x/commons` |
| `market_invalid_no_quorum` | `group`, `action` | Resolution hook on `RESOLVED_INVALID` |

---

## 11. Integration Points

### 11.1. Programmatic Market Creation

`x/commons` (and any future internal caller) opens markets without a user transaction by calling the keeper directly:

```go
marketId, err := futarchyKeeper.CreateMarketInternal(
    ctx,
    creator,            // module account (e.g. x/commons module address)
    symbol,             // "CONF-Commons-1234"
    question,           // "Confidence Vote: Commons"
    durationBlocks,     // 72000
    redemptionBlocks,   // 302400
    subsidyCoin,        // 1000 SPARK from commons treasury
)
```

This path skips `MsgCreateMarket`'s trust-level check (the caller is a module account, not a member). Validation for `min_liquidity`, `max_duration`, and `max_redemption_delay` still applies.

### 11.2. Hook Subscription

`x/commons` registers itself as the hook consumer at app wiring time:

```go
futarchyKeeper.SetHooks(commonsKeeper)  // Keeper implements FutarchyHooks
```

`MultiFutarchyHooks` is available for composing multiple consumers if more modules need to react in the future.

### 11.3. Late-Wired Keepers

`x/futarchy` depends on `x/rep` (for trust gating) and `x/commons` (for council authorization). Both are late-wired in `app.go` via `SetRepKeeper` and `SetCommonsKeeper`, sharing a `lateKeepers` pointer so all value copies of the keeper see the update. This breaks the cycle that would otherwise form: `commons -> futarchy -> rep -> commons`.

---

## 12. Security Considerations

### 12.1. Trust-Level Gating

`MsgCreateMarket` requires `TRUST_LEVEL_ESTABLISHED` and fails closed when the rep keeper is unwired (rather than allowing creation by default). This limits market creation to accounts that have established themselves in the system, preventing a flood of low-quality or grief markets.

### 12.2. Numerical Stability

`Exp` and `Ln` use range reduction (Section 7.1) and every LMSR formula is written so `Exp` only sees non-positive arguments, so nothing overflows and nothing needs clamping; `Exp` returns an error for an argument above 100 instead of silently flattening it, so a future caller that forgets the reduced form fails loudly. `max_lmsr_exponent` (default 20, compiled ceiling 30) bounds how far a trade may push `|qY - qN| / b`; past it the trade is rejected instead of mispriced. Trades that would push the inner term `1 - exp(...)` to zero or below are rejected with "would deplete market liquidity", and a trade whose computed `shares_out` is not positive is rejected.

### 12.3. Gas-Metered Math

Each `Exp` / `Ln` iteration consumes `LmsrIterationGasCost = 200` gas, capped at `MaxIterations = 100`. This ensures the worst-case cost of a trade is bounded and paid for by the caller, even though the series loops are not constant-time.

### 12.4. Trapped-Funds Prevention (FUTARCHY-S2-1)

Earlier versions refunded the creator the full `initial_liquidity` on cancellation and never paid out outstanding shares. That behavior trapped trader funds in the module account whenever a market was cancelled or resolved invalid with non-zero pools. The current implementation:

- Snapshots `settlement_price_yes` at cancellation / invalid-resolution time.
- Pays the creator only the residual of Section 7.3: `b * H(p_yes)` when the market settles at the pools' own price, `C(q) - qY * p - qN * (1 - p)` when an INVALID market settles at the time-weighted price.
- Pays each share holder the settlement value of their shares via `MsgRedeem`.

This guarantees the module account is solvent: creator residual + holder payouts <= collateral on hand (`C(q)`), with the difference being truncation dust.

The claim is checked by the `futarchy/solvency` invariant (`keeper/invariants.go`, FUT-05; x/crisis is not wired, `go test ./app -run TestInvariants` evaluates it). Per collateral denom, the module balance must cover: `C(q_yes, q_no)` for every `ACTIVE` market; the outstanding winning share supply plus the unpaid residual for `RESOLVED_YES` / `RESOLVED_NO`; `supply_yes * p_yes + supply_no * (1 - p_yes)` plus the unpaid residual for `CANCELLED` / `RESOLVED_INVALID`. A tolerance of 10 base units per market absorbs last-digit rounding (all truncations round in the module's favour).

### 12.5. Pool Pointer Aliasing

`CreateMarketInternal` deliberately allocates separate `math.Int` variables for `pool_yes` and `pool_no`. Sharing a pointer would alias the two pools and cause mutations to one to mutate both, silently corrupting LMSR state.

### 12.6. Active Index Cleanup

The EndBlocker is defensive about the `ActiveMarkets` index. Orphan entries (market missing) and stale entries (market not in `ACTIVE`) are removed and skipped instead of failing the block. Resolution work per block is capped at `MaxResolutionsPerBlock` (FUT-09), so many cheap markets ending at the same height cannot stall a block.

### 12.7. Two-Tier Authority

Critical pricing parameters (`min_liquidity`, `default_min_tick`, `max_lmsr_exponent`) are governance-only so the Operations Committee cannot reduce the LMSR safety bounds without a full proposal. Operational knobs (fee, durations) move through the lighter committee path, which requires the committee policy address (an executed committee proposal), never a single member (FUT-10). `trading_fee_bps` is bounded by the compiled `MaxTradingFeeBps = 500`.

### 12.8. Known Limits of the Confidence-Market Hardening

The self-trade block, the volume floor and the warmup raise the cost of moving a confidence vote. They do not make it impossible, and three limits are accepted as they stand:

1. **The self-trade block stops addresses, not people.** `MsgTrade` refuses the members of the target council (`ErrCouncilMemberCannotTrade`). A council member who trades from a second account that is not a member of that council is not refused: the chain cannot tell whose account it is. The block removes the trade that needs no preparation; the time-weighted price and the other traders are what a determined member still has to beat.
2. **The volume floor counts gross input.** `total_volume` adds the amount paid into every trade, on either side. One account that buys YES and NO in comparable amounts reaches `min_resolution_volume` while moving the price little and paying only the trading fee on that volume (0.3 SPARK per 100 SPARK at the default fee), plus whatever its two positions lose at settlement. The floor therefore prices a resolution at fees, not at conviction: it keeps an untouched or dust market from moving tenure, and it does not prove that many traders took part.
3. **The warmup moves the first-mover position, it does not remove it.** Blocks before `twap_start_height` do not enter the time-weighted price, so a trade in block 1 no longer locks in the average before anyone can react. The same advantage now sits at the last warmup block: a trade placed just before the window opens sets the price the window starts from. Others can trade against it from the first counted block on, and a price held against them costs the holder; a market nobody else trades still resolves on that one position.

None of the three lets a trader take more than the market holds: payouts stay bounded by `C(q)` (Section 12.4) and the outcome only extends or shortens a council term.

---

## 13. Future Considerations

1. **More-than-binary markets**: extend the LMSR cost function to `n` outcomes.
2. **Market parameter recording**: no longer needed for reproducibility. `max_lmsr_exponent` only gates trades and no longer enters cost, settlement or residual math, so a param change does not reprice open markets.
3. **Council self-trading (implemented)**: `x/commons` tags Confidence Vote markets with `target_group_policy` (`SetMarketTargetGroupPolicy`), and `MsgTrade` blocks members of the target council (`ErrCouncilMemberCannotTrade`). Combined with `min_resolution_volume` and `twap_warmup_bps`, this mitigates self-trading, dust-market manipulation, and Block-1 TWAP squatting. Section 12.8 lists what these three do not stop.
3. **Gas refund on small trades**: optionally rebate truncation-induced dust losses on `Redeem`.
4. **Generalized hooks**: add `BeforeMarketResolved` / `AfterMarketCancelled` if other modules need finer-grained reactions.
5. **Conviction-weighted markets**: integrate with `x/rep` conviction so reputation can be staked alongside SPARK in confidence votes.

---

## 14. File References

- Proto definitions: `proto/sparkdream/futarchy/v1/*.proto`
- Keeper logic: `x/futarchy/keeper/`
  - LMSR market math entry points: `keeper/msg_server_create_market.go`, `keeper/msg_server_trade.go`, `keeper/market_logic.go`
  - Resolution and settlement: `module/abci.go`, `keeper/settlement.go`
  - Cancellation, redemption, withdrawal: `keeper/msg_server_cancel_market.go`, `keeper/msg_server_redeem.go`, `keeper/msg_server_withdraw_liquidity.go`
  - Late keeper wiring: `keeper/keeper.go`, `keeper/keeper_helpers.go`
- LMSR primitives and gas metering: `x/futarchy/types/lmsr.go`
- Types, errors, hooks, expected keepers: `x/futarchy/types/`
- Module setup, EndBlocker, genesis: `x/futarchy/module/`
- Resolution loop, TWAP, automatic residual refund: `x/futarchy/keeper/resolution.go`
- Solvency invariant: `x/futarchy/keeper/invariants.go`
- Confidence-vote integration: `x/commons/keeper/governance_logic.go`, `x/commons/keeper/hooks.go`
- README summary: `x/futarchy/README.md`
