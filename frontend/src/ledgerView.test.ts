import { describe, expect, it } from "vitest";
import { signedWholeMoney, wholeMoney } from "./ledgerView";

describe("wholeMoney & signedWholeMoney", () => {
  it("rounds exact decimal strings half away from zero to integers", () => {
    expect(wholeMoney(null)).toBe("—");
    expect(wholeMoney(undefined)).toBe("—");
    expect(wholeMoney("")).toBe("—");
    expect(wholeMoney("0.00")).toBe("0");
    expect(wholeMoney("0.49")).toBe("0");
    expect(wholeMoney("0.50")).toBe("1");
    expect(wholeMoney("-0.49")).toBe("0");
    expect(wholeMoney("-0.50")).toBe("-1");
    expect(wholeMoney("218172.37")).toBe("218,172");
    expect(wholeMoney("218172.50")).toBe("218,173");
    expect(wholeMoney("-73.21")).toBe("-73");
    expect(wholeMoney("-73.50")).toBe("-74");
    expect(wholeMoney("9999999999999.99")).toBe("10,000,000,000,000");
  });

  it("formats signed integer amounts without +0 or -0", () => {
    expect(signedWholeMoney(null)).toBe("—");
    expect(signedWholeMoney("0.00")).toBe("0");
    expect(signedWholeMoney("0.49")).toBe("0");
    expect(signedWholeMoney("-0.49")).toBe("0");
    expect(signedWholeMoney("0.50")).toBe("+1");
    expect(signedWholeMoney("-0.50")).toBe("-1");
    expect(signedWholeMoney("2547.40")).toBe("+2,547");
    expect(signedWholeMoney("2547.50")).toBe("+2,548");
    expect(signedWholeMoney("-3075.00")).toBe("-3,075");
  });
});
