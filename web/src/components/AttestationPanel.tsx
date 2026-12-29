import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, type ZooromptClient } from "../api/client";
import type {
  AnchorCommitmentDTO,
  AttestationReceiptDTO,
  ContributionReceiptDTO,
  ExecutionReceiptV1DTO,
  MerkleBatchDTO,
  MerkleInclusionProofDTO,
  SigningIdentityDTO,
  VerificationReportDTO,
} from "../api/schemas";
import { IconLock, IconPluginShield } from "./Icons";

export interface AttestationPanelProps {
  client: ZooromptClient | null;
  optInEnabled: boolean;
  onContributionSubmitted?: (receipt: ContributionReceiptDTO) => void;
}

interface FormattedError {
  code: string;
  message: string;
}

function toFormattedError(err: unknown, fallback: string): FormattedError {
  if (err instanceof ApiError) {
    return { code: err.code, message: err.message };
  }
  if (err instanceof Error) {
    return { code: "CLIENT_ERROR", message: err.message };
  }
  return { code: "UNKNOWN_ERROR", message: fallback };
}

function formatTimestamp(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso.slice(0, 19).replace("T", " ");
  }
  const yyyy = date.getFullYear();
  const mm = String(date.getMonth() + 1).padStart(2, "0");
  const dd = String(date.getDate()).padStart(2, "0");
  const hh = String(date.getHours()).padStart(2, "0");
  const mi = String(date.getMinutes()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd} ${hh}:${mi}`;
}

function truncateHex(hex: string, head = 16, tail = 10): string {
  if (!hex) return "—";
  if (hex.length <= head + tail + 3) return hex;
  return `${hex.slice(0, head)}…${hex.slice(-tail)}`;
}

function flipLastHexNibble(hex: string): string {
  if (!hex) return hex;
  const last = hex.charAt(hex.length - 1).toLowerCase();
  const flipped = last === "0" ? "1" : "0";
  return `${hex.slice(0, -1)}${flipped}`;
}

function formatScore(score: number): string {
  return Number.isInteger(score) ? String(score) : score.toFixed(1);
}

const SHA256_HEX_RE = /^[0-9a-f]{64}$/;

export const AttestationPanel: React.FC<AttestationPanelProps> = ({
  client,
  optInEnabled,
  onContributionSubmitted,
}) => {
  const [identity, setIdentity] = useState<SigningIdentityDTO | null>(null);
  const [receipts, setReceipts] = useState<AttestationReceiptDTO[]>([]);
  const [listMerkleRoot, setListMerkleRoot] = useState<string>("");
  const [loading, setLoading] = useState<boolean>(false);
  const [loadError, setLoadError] = useState<FormattedError | null>(null);

  const [selectedReceiptId, setSelectedReceiptId] = useState<string>("");

  const [merkleBatch, setMerkleBatch] = useState<MerkleBatchDTO | null>(null);
  const [batchBusy, setBatchBusy] = useState<boolean>(false);
  const [batchError, setBatchError] = useState<FormattedError | null>(null);

  const [useAnchorVerify, setUseAnchorVerify] = useState<boolean>(false);
  const [anchorId, setAnchorId] = useState<string>("anc-l2-local-preview-01");
  const [anchorChainName, setAnchorChainName] = useState<string>("base");
  const [anchorNetwork, setAnchorNetwork] = useState<string>("sepolia");
  const [anchorMerkleRoot, setAnchorMerkleRoot] = useState<string>("");
  const [anchorBlockNumber, setAnchorBlockNumber] = useState<string>("12000000");
  const [anchorTxHash, setAnchorTxHash] = useState<string>(
    "0x0000000000000000000000000000000000000000000000000000000000000001",
  );
  const [checkReplay, setCheckReplay] = useState<boolean>(false);

  const [verifyBusy, setVerifyBusy] = useState<boolean>(false);
  const [verifyError, setVerifyError] = useState<FormattedError | null>(null);
  const [verifyReport, setVerifyReport] =
    useState<VerificationReportDTO | null>(null);
  const [lastVerifyMode, setLastVerifyMode] = useState<
    "standard" | "tamper" | null
  >(null);

  const [consentChecked, setConsentChecked] = useState<boolean>(false);
  const [submitBusy, setSubmitBusy] = useState<boolean>(false);
  const [submitError, setSubmitError] = useState<FormattedError | null>(null);
  const [submitSuccess, setSubmitSuccess] =
    useState<ContributionReceiptDTO | null>(null);

  const loadData = useCallback(async () => {
    if (!client) {
      setIdentity(null);
      setReceipts([]);
      setListMerkleRoot("");
      return;
    }
    setLoading(true);
    setLoadError(null);
    try {
      const [keyInfo, receiptList] = await Promise.all([
        client.getAttestationKey(),
        client.listAttestationReceipts(50),
      ]);
      setIdentity(keyInfo);
      setReceipts(receiptList.items);
      setListMerkleRoot(receiptList.merkleRoot);
      setSelectedReceiptId((prev) => {
        if (prev && receiptList.items.some((r) => r.id === prev)) {
          return prev;
        }
        return receiptList.items[0]?.id ?? "";
      });
    } catch (err) {
      setLoadError(
        toFormattedError(
          err,
          "암호화 실행 증명 키 및 영수증 목록을 불러오지 못했습니다.",
        ),
      );
    } finally {
      setLoading(false);
    }
  }, [client]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const selectedReceipt: AttestationReceiptDTO | null = useMemo(() => {
    if (receipts.length === 0) return null;
    return receipts.find((r) => r.id === selectedReceiptId) ?? receipts[0];
  }, [receipts, selectedReceiptId]);

  const activeMerkleRoot =
    merkleBatch?.merkleRoot ||
    selectedReceipt?.merkleRoot ||
    listMerkleRoot ||
    "";

  // Keep anchorMerkleRoot pre-filled when a batch root becomes available
  useEffect(() => {
    if (activeMerkleRoot && !anchorMerkleRoot) {
      setAnchorMerkleRoot(activeMerkleRoot);
    }
  }, [activeMerkleRoot, anchorMerkleRoot]);

  const matchingProof: MerkleInclusionProofDTO | undefined = useMemo(() => {
    if (!merkleBatch || !selectedReceipt) return undefined;
    return merkleBatch.proofs.find(
      (p) => p.leafHash === selectedReceipt.receipt.leafHash,
    );
  }, [merkleBatch, selectedReceipt]);

  const handleSelectReceipt = (receiptId: string) => {
    setSelectedReceiptId(receiptId);
    setVerifyReport(null);
    setVerifyError(null);
    setLastVerifyMode(null);
    setConsentChecked(false);
    setSubmitError(null);
    setSubmitSuccess(null);
  };

  const handleBuildMerkleBatch = async () => {
    if (!client || receipts.length === 0) return;
    setBatchBusy(true);
    setBatchError(null);
    try {
      const batch = await client.buildAttestationMerkleBatch({});
      setMerkleBatch(batch);
      setListMerkleRoot(batch.merkleRoot);
      setAnchorMerkleRoot(batch.merkleRoot);
      // Refresh local receipt records so anchorStatus & merkleRoot stay synchronized
      try {
        const refreshed = await client.listAttestationReceipts(50);
        setReceipts(refreshed.items);
        if (refreshed.merkleRoot) {
          setListMerkleRoot(refreshed.merkleRoot);
        }
      } catch {
        // Non-fatal: batch itself succeeded
      }
    } catch (err) {
      setBatchError(
        toFormattedError(err, "RFC 6962 Merkle 배치 생성에 실패했습니다."),
      );
    } finally {
      setBatchBusy(false);
    }
  };

  const buildOptionalAnchor = (): AnchorCommitmentDTO | undefined => {
    if (!useAnchorVerify) return undefined;
    const trimmedRoot = anchorMerkleRoot.trim().toLowerCase();
    if (!SHA256_HEX_RE.test(trimmedRoot)) {
      throw new Error(
        "L2 Anchor merkleRoot는 64자리 소문자 16진수 SHA-256 해시여야 합니다.",
      );
    }
    const parsedBlock = Number.parseInt(anchorBlockNumber, 10);
    return {
      anchorId: anchorId.trim() || "anc-l2-local-preview-01",
      chainName: anchorChainName.trim() || "base",
      network: anchorNetwork.trim() || "sepolia",
      merkleRoot: trimmedRoot,
      leafCount: Math.max(1, merkleBatch?.leafCount ?? receipts.length),
      blockNumber:
        Number.isFinite(parsedBlock) && parsedBlock >= 0 ? parsedBlock : 0,
      txHash:
        anchorTxHash.trim() ||
        "0x0000000000000000000000000000000000000000000000000000000000000001",
      anchoredAt:
        merkleBatch?.computedAt ??
        selectedReceipt?.createdAt ??
        new Date().toISOString(),
    };
  };

  const handleVerifyReceipt = async () => {
    if (!client || !selectedReceipt) return;
    setVerifyBusy(true);
    setVerifyError(null);
    setLastVerifyMode("standard");
    try {
      const anchor = buildOptionalAnchor();
      const report = await client.verifyAttestation({
        receipt: selectedReceipt.receipt,
        ...(matchingProof ? { proof: matchingProof } : {}),
        ...(anchor ? { anchor } : {}),
        checkReplay,
      });
      setVerifyReport(report);
    } catch (err) {
      setVerifyReport(null);
      setVerifyError(
        toFormattedError(err, "오프라인 암호화 검증 중 오류가 발생했습니다."),
      );
    } finally {
      setVerifyBusy(false);
    }
  };

  const handleTamperTest = async () => {
    if (!client || !selectedReceipt) return;
    setVerifyBusy(true);
    setVerifyError(null);
    setLastVerifyMode("tamper");
    try {
      const tamperedReceipt: ExecutionReceiptV1DTO = {
        ...selectedReceipt.receipt,
        verdictHash: flipLastHexNibble(selectedReceipt.receipt.verdictHash),
      };
      const report = await client.verifyAttestation({
        receipt: tamperedReceipt,
        ...(matchingProof ? { proof: matchingProof } : {}),
      });
      setVerifyReport(report);
    } catch (err) {
      setVerifyReport(null);
      setVerifyError(
        toFormattedError(
          err,
          "1비트 변조 시뮬레이션 검증 중 오류가 발생했습니다.",
        ),
      );
    } finally {
      setVerifyBusy(false);
    }
  };

  const handleSubmitRow27 = async () => {
    if (!client || !selectedReceipt || !optInEnabled || !consentChecked) return;
    setSubmitBusy(true);
    setSubmitError(null);
    setSubmitSuccess(null);
    try {
      const contribReceipt = await client.submitAttestation({
        receiptId: selectedReceipt.id,
        authorConfirmedConsent: true,
      });
      setSubmitSuccess(contribReceipt);
      onContributionSubmitted?.(contribReceipt);
    } catch (err) {
      setSubmitError(
        toFormattedError(
          err,
          "Row 27 암호화 증명 제출(Opt-In)이 거부되었습니다.",
        ),
      );
    } finally {
      setSubmitBusy(false);
    }
  };

  const canSubmitRow27 = Boolean(
    client && optInEnabled && consentChecked && selectedReceipt && !submitBusy,
  );

  return (
    <section
      className="ui-card stack-md attest-panel"
      data-testid="attestation-panel"
    >
      {/* 1. Header */}
      <div className="row-between">
        <div className="row-inline">
          <IconPluginShield size={18} />
          <IconLock size={14} />
          <h3 className="type-heading">
            암호화 실행 증명 · Cryptographic Proof-of-Execution (F-56)
          </h3>
          <span className="badge-mono pass">Ed25519 · OS Keychain Only</span>
          <span className="badge-mono">Zero Wallet · Zero PII</span>
        </div>
        <button
          type="button"
          className="btn btn-sm"
          disabled={loading || !client}
          onClick={() => void loadData()}
          data-testid="attest-refresh-btn"
        >
          <span>{loading ? "갱신 중..." : "새로고침"}</span>
        </button>
      </div>

      <p className="prose">
        암호화폐 지갑·가스비·프롬프트 원문 없이 로컬 OS 키체인의{" "}
        <span className="mono">Ed25519</span> 서명키만으로 실행 결과를
        해시 커밋먼트 영수증으로 서명하고, RFC 6962 Merkle 트리 배치 및
        Pure-Go 오프라인 검증을 수행합니다 (D-26).
      </p>

      {!client && (
        <div className="banner-notice warn">
          로컬 API 클라이언트가 연결되면 키체인 서명키 조회 및 오프라인 검증을
          사용할 수 있습니다.
        </div>
      )}

      {loadError && (
        <div className="banner-notice fail" role="alert">
          <strong className="mono">{loadError.code}:</strong>{" "}
          {loadError.message}
        </div>
      )}

      {/* 2. Local Ed25519 Keychain Identity Card */}
      <div
        className="attest-identity-card stack-sm"
        data-testid="attest-identity-card"
      >
        <div className="row-between">
          <div className="row-inline">
            <IconLock size={14} />
            <strong className="type-heading">
              로컬 Ed25519 키체인 서명 신원 (Signing Identity)
            </strong>
          </div>
          <span
            className={`badge-mono ${
              identity?.configured ? "pass" : "warn"
            }`}
          >
            {identity?.configured
              ? "키체인 서명키 활성"
              : "미생성 · 첫 영수증 발급 시 자동 생성"}
          </span>
        </div>

        <div className="kv-grid">
          <span className="kv-key">algorithm</span>
          <span className="kv-val mono">{identity?.algorithm ?? "ed25519"}</span>

          <span className="kv-key">keychainSlot</span>
          <span className="kv-val mono">
            {identity?.keychainSlot ?? "attestation_signing_key"}
          </span>

          <span className="kv-key">publicKeyFingerprint</span>
          <span
            className="kv-val mono"
            data-testid="attest-key-fingerprint"
          >
            {identity?.publicKeyFingerprint || "—"}
          </span>

          <span className="kv-key">publicKeyHex</span>
          <span
            className="kv-val mono"
            title={identity?.publicKeyHex || undefined}
          >
            {identity?.publicKeyHex
              ? truncateHex(identity.publicKeyHex, 18, 12)
              : "—"}
          </span>
        </div>

        <p className="type-micro secondary">
          개인키 시드는 OS 키체인 외부로 절대 내보내지 않으며(N-08),
          API/DB/블록체인에 기록되지 않습니다.
        </p>
      </div>

      {/* 3. Local Append-Only Receipts List & RFC 6962 Merkle Batcher */}
      <div className="attest-receipt-section stack-sm">
        <div className="row-between">
          <div className="row-inline">
            <strong className="type-heading">
              로컬 Append-Only 실행 증명 영수증
            </strong>
            <span
              className="badge-mono"
              data-testid="attest-receipt-count"
            >
              {receipts.length}개 영수증
            </span>
            {activeMerkleRoot && (
              <span
                className="badge-mono pass"
                title={activeMerkleRoot}
              >
                root:{activeMerkleRoot.slice(0, 14)}
              </span>
            )}
          </div>
          <button
            type="button"
            className="btn btn-secondary"
            disabled={!client || batchBusy || receipts.length === 0}
            onClick={() => void handleBuildMerkleBatch()}
            data-testid="attest-build-merkle-btn"
          >
            <span>
              {batchBusy ? "Merkle 트리 계산 중..." : "RFC 6962 Merkle 배치 생성"}
            </span>
          </button>
        </div>

        {batchError && (
          <div className="banner-notice fail" role="alert">
            <strong className="mono">{batchError.code}:</strong>{" "}
            {batchError.message}
          </div>
        )}

        {receipts.length === 0 ? (
          <div className="empty-state-box">
            <p className="type-micro secondary">
              아직 발급된 Ed25519 실행 증명 영수증이 없습니다.{" "}
              <strong>Prompt Level Test (Arena)</strong> 공식 통과 결과나{" "}
              <strong>Experiments</strong> 완료 건에서 1클릭으로 실행 영수증을
              발급해 보세요.
            </p>
          </div>
        ) : (
          <div
            className="attest-receipt-list"
            data-testid="attest-receipt-list"
          >
            {receipts.map((item) => {
              const isSelected = selectedReceipt?.id === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  className={`attest-receipt-card${
                    isSelected ? " is-selected" : ""
                  }`}
                  aria-pressed={isSelected}
                  onClick={() => handleSelectReceipt(item.id)}
                  data-testid="attest-receipt-card"
                >
                  <div className="row-between">
                    <span className="row-inline">
                      <span className="badge-mono">{item.sourceKind}</span>
                      <span className="mono type-micro">{item.sourceId}</span>
                    </span>
                    <span
                      className={`badge-mono ${
                        item.anchorStatus === "l2_anchored" ||
                        item.anchorStatus === "merkle_batched"
                          ? "pass"
                          : ""
                      }`}
                    >
                      {item.anchorStatus}
                    </span>
                  </div>

                  <div className="row-between type-micro mono">
                    <span>
                      runner:{item.runnerKind} · class:{item.dataClass} · score:
                      {formatScore(item.receipt.metrics.score)}
                    </span>
                    <span className="muted">
                      {formatTimestamp(item.createdAt)}
                    </span>
                  </div>

                  <div className="row-between type-micro mono muted">
                    <span title={item.receipt.leafHash}>
                      leaf:{item.receipt.leafHash.slice(0, 14)}
                    </span>
                    <span>key:{item.receipt.publicKeyFingerprint}</span>
                  </div>
                </button>
              );
            })}
          </div>
        )}

        {/* RFC 6962 Merkle Batch Box */}
        {merkleBatch && (
          <div
            className="attest-merkle-box stack-sm"
            data-testid="attest-merkle-box"
          >
            <div className="row-between">
              <strong className="type-heading">
                RFC 6962 Merkle Tree 배치 결과
              </strong>
              <span className="badge-mono pass">
                {merkleBatch.leafCount} leaves ·{" "}
                {formatTimestamp(merkleBatch.computedAt)}
              </span>
            </div>

            <div className="kv-grid">
              <span className="kv-key">merkleRoot</span>
              <span
                className="kv-val mono"
                data-testid="attest-merkle-root"
              >
                {merkleBatch.merkleRoot}
              </span>
              <span className="kv-key">leafCount</span>
              <span className="kv-val mono">{merkleBatch.leafCount}</span>
              <span className="kv-key">computedAt</span>
              <span className="kv-val mono">{merkleBatch.computedAt}</span>
            </div>

            {matchingProof && (
              <div className="stack-xs">
                <div className="row-between">
                  <strong className="type-micro">
                    선택 영수증 Merkle Inclusion Proof
                  </strong>
                  <span className="type-micro mono muted">
                    leafIndex #{matchingProof.leafIndex} / treeSize{" "}
                    {matchingProof.treeSize} · {matchingProof.auditPath.length}{" "}
                    sibling hashes
                  </span>
                </div>
                {matchingProof.auditPath.length === 0 ? (
                  <p className="type-micro mono muted">
                    단일 리프 트리 (treeSize = 1) — leafHash가 곧 merkleRoot입니다.
                  </p>
                ) : (
                  <div className="stack-xs">
                    {matchingProof.auditPath.map((sibling, idx) => (
                      <div
                        key={`${sibling}-${idx}`}
                        className="row-between type-micro mono"
                      >
                        <span className="badge-mono">
                          #{idx} ·{" "}
                          {matchingProof.siblingsRight[idx] ? "RIGHT" : "LEFT"}
                        </span>
                        <span title={sibling}>{sibling}</span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </div>

      {/* 4. Selected Receipt Hash-Only Commitment Inspector + Offline Verifier */}
      {selectedReceipt && (
        <div
          className="attest-verify-panel stack-md"
          data-testid="attest-verify-panel"
        >
          <div className="row-between">
            <div className="row-inline">
              <strong className="type-heading">
                해시 전용 커밋먼트 검사기 &amp; Pure-Go 오프라인 검증기
              </strong>
              <span className="badge-mono pass">Zero Prompt Plaintext</span>
            </div>
            <span className="type-micro mono muted">
              {selectedReceipt.receipt.schemaVersion} ·{" "}
              {selectedReceipt.receipt.modelFamily}
            </span>
          </div>

          <p className="type-micro secondary">
            아래 영수증에는 프롬프트 원문이나 개인정보가 단 1바이트도 포함되지
            않으며, 솔트된 SHA-256 커밋먼트와 수치 메트릭·Ed25519 서명만
            포함됩니다.
          </p>

          <div className="attest-hash-grid">
            <div className="stack-xs">
              <span className="type-micro muted">saltedPromptCommitment</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.saltedPromptCommitment}
              >
                {selectedReceipt.receipt.saltedPromptCommitment}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">environmentHash</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.environmentHash}
              >
                {selectedReceipt.receipt.environmentHash}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">contextMerkleRoot</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.contextMerkleRoot}
              >
                {selectedReceipt.receipt.contextMerkleRoot}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">verdictHash</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.verdictHash}
              >
                {selectedReceipt.receipt.verdictHash}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">metricCommitment</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.metricCommitment}
              >
                {selectedReceipt.receipt.metricCommitment}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">receiptNonce</span>
              <span className="mono type-micro">
                {selectedReceipt.receipt.receiptNonce}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">timestampBucket</span>
              <span className="mono type-micro">
                {selectedReceipt.receipt.timestampBucket}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">leafHash</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.leafHash}
              >
                {selectedReceipt.receipt.leafHash}
              </span>
            </div>
            <div className="stack-xs">
              <span className="type-micro muted">signatureHex (Ed25519)</span>
              <span
                className="mono type-micro"
                title={selectedReceipt.receipt.signatureHex}
              >
                {selectedReceipt.receipt.signatureHex.slice(0, 24)}…
              </span>
            </div>
          </div>

          {/* Optional Verification Controls (L2 Anchor & Replay Check) */}
          <div className="stack-xs">
            <div className="row-inline">
              <label className="row-inline type-micro">
                <input
                  type="checkbox"
                  checked={useAnchorVerify}
                  onChange={(e) => setUseAnchorVerify(e.target.checked)}
                />
                <span>
                  L2 Anchor Commitment 대조 포함 (선택 · Zero-Wallet 오프라인
                  앵커 검증)
                </span>
              </label>
              <label className="row-inline type-micro">
                <input
                  type="checkbox"
                  checked={checkReplay}
                  onChange={(e) => setCheckReplay(e.target.checked)}
                />
                <span>리플레이 방지 확인 (checkReplay)</span>
              </label>
            </div>

            {useAnchorVerify && (
              <div className="ui-card stack-xs">
                <div className="split-2">
                  <div className="field-group">
                    <label className="field-label" htmlFor="attest-anchor-id">
                      anchorId
                    </label>
                    <input
                      id="attest-anchor-id"
                      type="text"
                      className="input-control mono"
                      value={anchorId}
                      onChange={(e) => setAnchorId(e.target.value)}
                    />
                  </div>
                  <div className="field-group">
                    <label
                      className="field-label"
                      htmlFor="attest-anchor-chain"
                    >
                      chainName / network
                    </label>
                    <div className="row-inline">
                      <input
                        id="attest-anchor-chain"
                        type="text"
                        className="input-control mono"
                        value={anchorChainName}
                        onChange={(e) => setAnchorChainName(e.target.value)}
                        aria-label="L2 chain name"
                      />
                      <input
                        type="text"
                        className="input-control mono"
                        value={anchorNetwork}
                        onChange={(e) => setAnchorNetwork(e.target.value)}
                        aria-label="L2 network"
                      />
                    </div>
                  </div>
                </div>

                <div className="field-group">
                  <label className="field-label" htmlFor="attest-anchor-root">
                    merkleRoot (64-hex SHA-256)
                  </label>
                  <input
                    id="attest-anchor-root"
                    type="text"
                    className="input-control mono"
                    placeholder="Merkle 배치 생성 시 자동 채워집니다"
                    value={anchorMerkleRoot}
                    onChange={(e) => setAnchorMerkleRoot(e.target.value)}
                  />
                </div>

                <div className="split-2">
                  <div className="field-group">
                    <label
                      className="field-label"
                      htmlFor="attest-anchor-block"
                    >
                      blockNumber
                    </label>
                    <input
                      id="attest-anchor-block"
                      type="number"
                      min={0}
                      className="input-control mono"
                      value={anchorBlockNumber}
                      onChange={(e) => setAnchorBlockNumber(e.target.value)}
                    />
                  </div>
                  <div className="field-group">
                    <label className="field-label" htmlFor="attest-anchor-tx">
                      txHash
                    </label>
                    <input
                      id="attest-anchor-tx"
                      type="text"
                      className="input-control mono"
                      value={anchorTxHash}
                      onChange={(e) => setAnchorTxHash(e.target.value)}
                    />
                  </div>
                </div>
              </div>
            )}
          </div>

          {/* Verify & Tamper Actions */}
          <div className="row-inline">
            <button
              type="button"
              className="btn btn-primary"
              disabled={!client || verifyBusy}
              onClick={() => void handleVerifyReceipt()}
              data-testid="attest-verify-btn"
            >
              <span>
                {verifyBusy && lastVerifyMode === "standard"
                  ? "암호화 검증 중..."
                  : "오프라인 암호화 검증 (Verify Signature & Merkle)"}
              </span>
            </button>
            <button
              type="button"
              className="btn btn-secondary"
              disabled={!client || verifyBusy}
              onClick={() => void handleTamperTest()}
              data-testid="attest-tamper-btn"
            >
              <span>
                {verifyBusy && lastVerifyMode === "tamper"
                  ? "변조 시뮬레이션 중..."
                  : "1비트 변조 시뮬레이션 (Tamper Test)"}
              </span>
            </button>
          </div>

          {verifyError && (
            <div className="banner-notice fail" role="alert">
              <strong className="mono">{verifyError.code}:</strong>{" "}
              {verifyError.message}
            </div>
          )}

          {/* VerificationReportDTO Result */}
          {verifyReport && (
            <div
              className="attest-verify-result stack-sm"
              data-testid="attest-verify-result"
            >
              <div className="row-between">
                <div className="row-inline">
                  <span
                    className={`attest-status-pill ${
                      verifyReport.valid ? "pass" : "fail"
                    }`}
                    data-testid="attest-verify-verdict"
                  >
                    {verifyReport.valid
                      ? "VALID ✓ 검증 통과"
                      : "INVALID ✕ 변조/오류 탐지"}
                  </span>
                  {lastVerifyMode === "tamper" && (
                    <span className="badge-mono warn">
                      1비트 변조 테스트 결과
                    </span>
                  )}
                </div>
                <span className="type-micro mono muted">
                  key:{verifyReport.publicKeyFingerprint} · leaf:
                  {verifyReport.leafHash.slice(0, 14)}
                </span>
              </div>

              <div className="kv-grid">
                <span className="kv-key">signatureValid</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.signatureValid ? "pass" : "fail"
                    }`}
                  >
                    {verifyReport.signatureValid ? "PASS" : "FAIL"}
                  </span>
                </span>

                <span className="kv-key">hashOnlyValid</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.hashOnlyValid ? "pass" : "fail"
                    }`}
                  >
                    {verifyReport.hashOnlyValid ? "PASS" : "FAIL"}
                  </span>
                </span>

                <span className="kv-key">metricCommitmentValid</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.metricCommitmentValid ? "pass" : "fail"
                    }`}
                  >
                    {verifyReport.metricCommitmentValid ? "PASS" : "FAIL"}
                  </span>
                </span>

                <span className="kv-key">leafHashValid</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.leafHashValid ? "pass" : "fail"
                    }`}
                  >
                    {verifyReport.leafHashValid ? "PASS" : "FAIL"}
                  </span>
                </span>

                <span className="kv-key">merkleProof</span>
                <span className="kv-val mono">
                  {verifyReport.merkleProofChecked ? (
                    <span
                      className={`badge-mono ${
                        verifyReport.merkleProofValid ? "pass" : "fail"
                      }`}
                    >
                      {verifyReport.merkleProofValid ? "PASS" : "FAIL"}
                    </span>
                  ) : (
                    <span className="badge-mono">미검사 (배치 미선택)</span>
                  )}
                </span>

                <span className="kv-key">anchorMatched</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.anchorMatched ? "pass" : ""
                    }`}
                  >
                    {verifyReport.anchorMatched ? "MATCHED" : "NOT CHECKED / FALSE"}
                  </span>
                </span>

                <span className="kv-key">replaySafe</span>
                <span className="kv-val mono">
                  <span
                    className={`badge-mono ${
                      verifyReport.replaySafe ? "pass" : "fail"
                    }`}
                  >
                    {verifyReport.replaySafe ? "SAFE" : "REPLAY DETECTED"}
                  </span>
                </span>
              </div>

              {verifyReport.error && (
                <div className="banner-notice fail" role="alert">
                  <strong>검증 실패 사유:</strong>{" "}
                  <span className="mono">{verifyReport.error}</span>
                </div>
              )}
            </div>
          )}
        </div>
      )}

      {/* 5. Row 27 (DestAttestation, default: OFF) Opt-In Hash-Only Submit Gate */}
      <div
        className="attest-submit-gate stack-sm"
        data-testid="attest-submit-gate"
      >
        <div className="row-between">
          <div className="row-inline">
            <strong className="type-heading">
              Row 27 증명 제출 게이트 (DestAttestation · default: OFF)
            </strong>
          </div>
          <span className={`badge-mono ${optInEnabled ? "pass" : "warn"}`}>
            {optInEnabled ? "Opt-In 활성" : "기본값 OFF · 차단됨"}
          </span>
        </div>

        <p className="type-micro secondary">
          Row 27 정책은 기본값이 <strong>OFF</strong>이며, Opt-In이 켜진
          경우에도 해시 커밋먼트 영수증만 제출합니다. 프롬프트 원문·개인정보·
          암호화폐 지갑은 일절 포함되지 않습니다.
        </p>

        {!optInEnabled && (
          <div
            className="banner-notice warn"
            data-testid="attest-optin-disabled-notice"
          >
            상단 Opt-In 기여 스위치가 꺼져 있어 Row 27 증명 제출이 차단되어
            있습니다 (default: OFF).
          </div>
        )}

        <label
          className="optin-switch-row"
          htmlFor="attest-consent-checkbox"
        >
          <input
            id="attest-consent-checkbox"
            type="checkbox"
            checked={consentChecked}
            disabled={!selectedReceipt}
            onChange={(e) => setConsentChecked(e.target.checked)}
            data-testid="attest-consent-checkbox"
          />
          <span>
            선택한 영수증이 해시 커밋먼트만 포함함을 확인했으며, Row 27 증명
            제출(Opt-In)에 동의합니다
          </span>
        </label>

        <div className="row-inline">
          <button
            type="button"
            className="btn btn-primary"
            disabled={!canSubmitRow27}
            onClick={() => void handleSubmitRow27()}
            data-testid="attest-submit-btn"
          >
            <span>
              {submitBusy
                ? "Row 27 증명 제출 중..."
                : "해시 전용 증명 영수증 제출 (Row 27 Opt-In)"}
            </span>
          </button>
          {selectedReceipt && (
            <span className="type-micro mono muted">
              대상 영수증: {selectedReceipt.id.slice(0, 12)} · leaf:
              {selectedReceipt.receipt.leafHash.slice(0, 12)}
            </span>
          )}
        </div>

        {submitSuccess && (
          <div
            className="banner-notice pass"
            role="status"
            data-testid="attest-submit-success"
          >
            Row 27 증명 제출 완료 · destination:{" "}
            <span className="mono">
              {submitSuccess.destination || "attestation"}
            </span>{" "}
            · receipt:{" "}
            <span className="mono">
              {submitSuccess.remoteReceiptId || submitSuccess.id}
            </span>{" "}
            · sha256:{" "}
            <span className="mono">
              {submitSuccess.payloadSha256.slice(0, 12)}
            </span>
          </div>
        )}

        {submitError && (
          <div
            className="banner-notice fail"
            role="alert"
            data-testid="attest-submit-error"
          >
            <strong className="mono">{submitError.code}:</strong>{" "}
            {submitError.message}
          </div>
        )}
      </div>
    </section>
  );
};
