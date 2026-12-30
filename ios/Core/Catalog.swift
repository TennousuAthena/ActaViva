import Foundation

// File sizes, immutable revisions and object IDs from the upstream public
// model manifests. LFS objects have a SHA-256, other files a Git blob ID.
struct ModelFile: Sendable {
    let name: String
    let bytes: Int64
    let object: String
    let source: String
}

enum ModelPack: String, CaseIterable, Identifiable, Sendable {
    case recognition, separation, voice
    var id: String { rawValue }
    var bytes: Int64 { files.reduce(0) { $0 + $1.bytes } }
    var files: [ModelFile] {
        switch self {
        case .recognition: Self.qwen + Self.tokenizer
        case .separation: Self.community
        case .voice: Self.speaker
        }
    }

    private static let qwen: [ModelFile] = [
        ("config.json", 656, "8847e1fb2bbde4b673b48e955ed542f1db2d4901"),
        ("decoder_part1.mlmodelc/analytics/coremldata.bin", 243, "de705821a0587cac5a531ed0db0f4fcfb5fbc66dc3456bf1ab587f28f33065ec"),
        ("decoder_part1.mlmodelc/coremldata.bin", 1263, "e39a9c89c9fe651729968db2dc570efabe62f51e8e5dd90dd17416adef961293"),
        ("decoder_part1.mlmodelc/metadata.json", 10422, "569d0fbb129716ed8aa6fc48bd524f22a7a50e0a"),
        ("decoder_part1.mlmodelc/model.mil", 391638, "25dfc7adb34900dbc56937dd4744f27f766799bb"),
        ("decoder_part1.mlmodelc/weights/weight.bin", 220344512, "10111bd2c90c7be3d3dd87294e03b0a766f079d5516a691d6ea349cd6981ae71"),
        ("decoder_part2.mlmodelc/analytics/coremldata.bin", 243, "7d31ea69629894b917576925cfb294254cfba00e6cf5aa39a35bcdd170b9760d"),
        ("decoder_part2.mlmodelc/coremldata.bin", 1257, "63689c12761296dbebf69aaf36b0d99ac1c27ca28148cc4a4f06af10328de8fb"),
        ("decoder_part2.mlmodelc/metadata.json", 10416, "a7890e1d6db9f9015a969626b6d053768ef65375"),
        ("decoder_part2.mlmodelc/model.mil", 394840, "983253901302331210ee966935b86c978e83e309"),
        ("decoder_part2.mlmodelc/weights/weight.bin", 376233664, "c42e4ab573e118f5da7bd599f35fcbc17a5f188433418ad1793ed474c55df092"),
        ("embedding.mlmodelc/analytics/coremldata.bin", 243, "ff5abcfdb13eab9fd720c620bddcba6cc7627629435bd603d1301e14a8df4993"),
        ("embedding.mlmodelc/coremldata.bin", 317, "1b541633a809478308ec4fc7c229583cfd98558f112b3a2dc454991cea1998c9"),
        ("embedding.mlmodelc/metadata.json", 1589, "8f2b113a557bdccd3243c633d0d9cef53aa16f38"),
        ("embedding.mlmodelc/model.mil", 1161, "4a1117d05004b2ab0d77f6382aa67b831b8ea125"),
        ("embedding.mlmodelc/weights/weight.bin", 155583168, "9c7ffa77178d5b7e6fa571ebb8e0fd40b6380d342139889958af56241f2d4e1f"),
        ("encoder.mlmodelc/analytics/coremldata.bin", 243, "604f14af96690891a3545cfcc0f3d0a6082500a40d4acc9f0f58e5ebb31270a8"),
        ("encoder.mlmodelc/coremldata.bin", 376, "78ab8af5d140777241d425526b15bd1f5ebeab27006565cbae3ad2bbdb197548"),
        ("encoder.mlmodelc/metadata.json", 2736, "e7ae46c446ebfc6b8816adb8253219d2e2229b20"),
        ("encoder.mlmodelc/model.mil", 1298756, "ccec22470cd5c549d96d78066121f1d427f54a98"),
        ("encoder.mlmodelc/weights/weight.bin", 186844416, "e935d3ce19a529ef560b2e3be4c0180a571e74975f7db80d91ad13226748d250")
    ].map { ModelFile(name: $0, bytes: Int64($1), object: $2, source: "aufklarer/Qwen3-ASR-CoreML/resolve/8c6bc87b87856930b435550e94ce47de710ce4ed/" + $0) }

    private static let tokenizer: [ModelFile] = [
        ("merges.txt", 1671853, "31349551d90c7606f325fe0f11bbb8bd5fa0d7c7"),
        ("tokenizer_config.json", 12487, "b93109843922a40c6654c5449d3bf95372267c66"),
        ("vocab.json", 2776833, "4783fe10ac3adce15ac8f358ef5462739852c569")
    ].map { ModelFile(name: $0, bytes: Int64($1), object: $2, source: "aufklarer/Qwen3-ASR-0.6B-MLX-4bit/resolve/bc441bd1e4295c1f42d9879f056049a925b6e013/" + $0) }

    private static let community: [ModelFile] = [
        ("config.json", 4154, "691b5da145b9563ac2efdbb119d7a23428a599ea"),
        ("embedding.mlmodelc/analytics/coremldata.bin", 243, "f4b5ad2e2ea815e334acaf162fa42e999ecd9881ecac4166ff43d6bc1d9322d6"),
        ("embedding.mlmodelc/coremldata.bin", 345, "3ad7a2f309143107fc5394f34592ce80482bf6dbe6831e0588cff44cbaa609e5"),
        ("embedding.mlmodelc/model.mil", 76426, "b5df6a5053b1236ebb613cf3022e9fa8278065ad"),
        ("embedding.mlmodelc/weights/weight.bin", 27430272, "1019c1bb4472abfe705da19db3b5d0764adcb2d59dabf766fef74f0963f810f2"),
        ("plda.safetensors", 199624, "aff6294b68b66adcbc1c2a402b1379ecfdd98d8d759dc2cca62b5380babea359"),
        ("segmentation.mlmodelc/analytics/coremldata.bin", 243, "44d83274cec5ccfe4a959eca359a89e4fd757b1872962449f2206784fb2031e5"),
        ("segmentation.mlmodelc/coremldata.bin", 328, "5385e1af87712e3027ac96915d3b85de9450681e73ef355dfadd4b274cc9ba58"),
        ("segmentation.mlmodelc/model.mil", 27100, "c73a61932d13825acc9ce4842d01fa9300a2d88c"),
        ("segmentation.mlmodelc/weights/weight.bin", 5960448, "d2c1c75adec19e64ea732808839b6b8da2968a8a26b8aa3e170ef283df44a6ca")
    ].map { ModelFile(name: $0, bytes: Int64($1), object: $2, source: "aufklarer/Pyannote-Community-1-CoreML/resolve/a14e6c420d56e8472850649b016a486fd0acbe81/" + $0) }

    private static let speaker: [ModelFile] = [
        ("config.json", 403, "335815cadbc827e7f31c580bb07785ab3b5cd5ba"),
        ("wespeaker.mlmodelc/analytics/coremldata.bin", 243, "f22f984e4419ebc6682dbe6a2ce990c876144eb6e43e9e4843b92917bdcd5ba7"),
        ("wespeaker.mlmodelc/coremldata.bin", 452, "bf152705e26efe04fac84bc332c395443d4b5c4cc1b2891ffd5e274e53b365b2"),
        ("wespeaker.mlmodelc/metadata.json", 2402, "eb980672d13e05ce31550e3c0a69d88a97f48dd8"),
        ("wespeaker.mlmodelc/model.mil", 71134, "544dca41a242e699b59196f55294e98bf2e9f4b6"),
        ("wespeaker.mlmodelc/weights/weight.bin", 13264960, "6dba18a57a81b1e872802ca4def29541bb7900ccff430d9b2040092cadd7d688")
    ].map { ModelFile(name: $0, bytes: Int64($1), object: $2, source: "aufklarer/WeSpeaker-ResNet34-LM-CoreML/resolve/b358f33f9e268a15aaf4aae0d4e747b82a8499e6/" + $0) }
}
