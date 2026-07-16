/** Extension configuration constants. */

export const VERSION = "0.1.0";

/** OPType and OPCommand constants — must match the bytes32 constants in InstructionSender.sol. */
export const OP_TYPE_KEY = "KEY";
export const OP_COMMAND_UPDATE = "UPDATE";
export const OP_COMMAND_SIGN = "SIGN";

/** AgentVault policy-gated operations. */
export const OP_TYPE_VAULT = "VAULT";
export const OP_COMMAND_POLICY_SIGN = "POLICY_SIGN";
